package server

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"strconv"
)

// The Java 26.4 (778) login key exchange (net.minecraft.util.crypto.SessionKeyExchange): both sides
// send an X25519 public key, HKDF-SHA256 turns the shared secret into an AES key per direction and
// two HMAC-SHA256 keys, the client proves it saw the same exchange with an integrity digest, and
// the session server is asked about the login with a digest of both public keys. The stream
// cipher is still AES/CFB8, with IVs drawn from java.util.Random seeded by the integrity digest.
// The server is side A, named "server"; the client is side B, named by its player name.

// kexSalt is vanilla's fixed HKDF salt, appended to the per-login salt.
var kexSalt = func() []byte {
	b := make([]byte, 24)
	binary.BigEndian.PutUint64(b[0:], uint64(3195254534265565831))
	binary.BigEndian.PutUint64(b[8:], uint64(8302438179253405948))
	binary.BigEndian.PutUint64(b[16:], uint64(6794457759077931664))
	return b
}()

// x25519SPKI is the X.509 SubjectPublicKeyInfo prefix of an X25519 key, as Java encodes it.
var x25519SPKI = []byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x03, 0x21, 0x00}

// serverName is the name vanilla gives the server side in the exchange.
const serverName = "server"

// x25519Encode is a public key as X.509 (the wire form).
func x25519Encode(pub *ecdh.PublicKey) []byte {
	return append(append([]byte{}, x25519SPKI...), pub.Bytes()...)
}

// x25519Decode reads an X.509 X25519 public key.
func x25519Decode(b []byte) (*ecdh.PublicKey, error) {
	if len(b) != len(x25519SPKI)+32 || string(b[:len(x25519SPKI)]) != string(x25519SPKI) {
		return nil, errors.New("login: not an X25519 public key")
	}
	return ecdh.X25519().NewPublicKey(b[len(x25519SPKI):])
}

// sessionKeys is the result of the exchange (SessionKeys).
type sessionKeys struct {
	aToB, bToA      []byte // AES-128 stream keys
	auth, integrity []byte // HMAC-SHA256 keys
	encA, encB      []byte // X.509 public keys
	nameA, nameB    string
	protocol        int32
	salt            int64
	authRequested   bool
}

func hkdfExtract(salt, ikm []byte) []byte {
	m := hmac.New(sha256.New, salt)
	m.Write(ikm)
	return m.Sum(nil)
}

func hkdfExpand(prk, info []byte, n int) []byte {
	var out, t []byte
	for i := byte(1); len(out) < n; i++ {
		m := hmac.New(sha256.New, prk)
		m.Write(t)
		m.Write(info)
		m.Write([]byte{i})
		t = m.Sum(nil)
		out = append(out, t...)
	}
	return out[:n]
}

// deriveSessionKeys runs the key agreement for side A (the server) or B (a client).
func deriveSessionKeys(own *ecdh.PrivateKey, peer *ecdh.PublicKey, sideA bool, nameA, nameB string, protocol int32, salt int64, authRequested bool) (*sessionKeys, error) {
	secret, err := own.ECDH(peer)
	if err != nil {
		return nil, err
	}
	encOwn, encPeer := x25519Encode(own.PublicKey()), x25519Encode(peer)
	k := &sessionKeys{nameA: nameA, nameB: nameB, protocol: protocol, salt: salt, authRequested: authRequested}
	if sideA {
		k.encA, k.encB = encOwn, encPeer
	} else {
		k.encA, k.encB = encPeer, encOwn
	}
	s := make([]byte, 8, 8+len(kexSalt))
	binary.BigEndian.PutUint64(s, uint64(salt))
	s = append(s, kexSalt...)
	prk := hkdfExtract(s, secret)
	auth := "a=" + nameA + ";b=" + nameB
	conn := auth + ";protocol=" + strconv.Itoa(int(protocol))
	k.aToB = hkdfExpand(prk, []byte("a_to_b;"+conn), 16)
	k.bToA = hkdfExpand(prk, []byte("b_to_a;"+conn), 16)
	k.auth = hkdfExpand(prk, []byte("authenticate;"+auth), 32)
	k.integrity = hkdfExpand(prk, []byte("verify;"+auth), 32)
	return k, nil
}

// integrityDigest is what the client sends to prove it saw the same exchange (computeIntegrityDigest).
func (k *sessionKeys) integrityDigest() []byte {
	m := hmac.New(sha256.New, k.integrity)
	var b [8]byte
	binary.BigEndian.PutUint32(b[:4], uint32(k.protocol))
	m.Write(b[:4])
	m.Write([]byte{'+'})
	binary.BigEndian.PutUint64(b[:], uint64(k.salt))
	m.Write(b[:])
	m.Write([]byte{'+'})
	if k.authRequested {
		m.Write([]byte{1})
	} else {
		m.Write([]byte{2})
	}
	m.Write([]byte{'+'})
	m.Write([]byte(k.nameA))
	m.Write([]byte{'+'})
	m.Write(k.encA)
	m.Write([]byte{'+'})
	m.Write([]byte(k.nameB))
	m.Write([]byte{'+'})
	m.Write(k.encB)
	return m.Sum(nil)
}

// serverID is the serverId both the client and the server give the session server
// (computeKeysAuthenticationDigest): the first 25 bytes of an HMAC of both public keys, in base32
// with the extended-hex alphabet.
func (k *sessionKeys) serverID() string {
	m := hmac.New(sha256.New, k.auth)
	m.Write(k.encA)
	m.Write([]byte{'+'})
	m.Write(k.encB)
	return base32.HexEncoding.EncodeToString(m.Sum(nil)[:25])
}

// streamIVs are the CFB8 IVs (StreamCryptoUtils.IVGenerator): java.util.Random seeded with
// Arrays.hashCode(integrity digest), first the server-to-client IV, then client-to-server.
func streamIVs(digest []byte) (s2c, c2s []byte) {
	h := int32(1)
	for _, b := range digest {
		h = 31*h + int32(int8(b))
	}
	r := newJavaRandom(int64(h))
	s2c, c2s = make([]byte, 16), make([]byte, 16)
	r.nextBytes(s2c)
	r.nextBytes(c2s)
	return s2c, c2s
}

// javaRandom is java.util.Random.
type javaRandom struct{ seed int64 }

func newJavaRandom(seed int64) *javaRandom {
	return &javaRandom{(seed ^ 0x5DEECE66D) & (1<<48 - 1)}
}

func (r *javaRandom) next(bits uint) int32 {
	r.seed = (r.seed*0x5DEECE66D + 0xB) & (1<<48 - 1)
	return int32(r.seed >> (48 - bits))
}

func (r *javaRandom) nextInt() int32 { return r.next(32) }

func (r *javaRandom) nextBytes(b []byte) {
	for i := 0; i < len(b); {
		rnd := r.nextInt()
		for n := min(len(b)-i, 4); n > 0; n-- {
			b[i] = byte(rnd)
			rnd >>= 8
			i++
		}
	}
}

// newKexKey is a fresh X25519 key pair (vanilla rekeys at most every few minutes; a key per login
// costs about 50 µs).
func newKexKey() (*ecdh.PrivateKey, error) { return ecdh.X25519().GenerateKey(rand.Reader) }
