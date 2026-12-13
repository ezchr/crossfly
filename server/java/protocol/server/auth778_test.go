package server

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	v778 "github.com/df-mc/dragonfly/server/java/protocol/v778"
	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

// java.util.Random(42): nextInt() is -1170105035, then 234785527 (values from the JDK).
func TestJavaRandom(t *testing.T) {
	r := newJavaRandom(42)
	if a, b := r.nextInt(), r.nextInt(); a != -1170105035 || b != 234785527 {
		t.Fatalf("got %d %d", a, b)
	}
	r = newJavaRandom(42)
	b := make([]byte, 6)
	r.nextBytes(b)
	// nextBytes takes each int's bytes low first: -1170105035 = 0xba419d35.
	if want := []byte{0x35, 0x9d, 0x41, 0xba, 0xf7, 0x8a}; !bytes.Equal(b[:6], want) {
		t.Fatalf("nextBytes %x, want %x", b, want)
	}
}

// RFC 5869 test case 1.
func TestHKDF(t *testing.T) {
	ikm, _ := hex.DecodeString("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b")
	salt, _ := hex.DecodeString("000102030405060708090a0b0c")
	info, _ := hex.DecodeString("f0f1f2f3f4f5f6f7f8f9")
	okm := hkdfExpand(hkdfExtract(salt, ikm), info, 42)
	if got := hex.EncodeToString(okm); got != "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865" {
		t.Fatalf("okm %s", got)
	}
}

// client778 does a 26.4 client's side of the key exchange after hello: it reads the key packet,
// answers it and returns the session keys and the integrity digest.
func client778(t *testing.T, c *wire.Conn, name string) (*sessionKeys, []byte) {
	t.Helper()
	id, body, err := c.ReadPacket()
	if err != nil || id != v778.ClientboundLoginKey {
		t.Fatalf("key: id %#x err %v", id, err)
	}
	r := wire.NewReader(body)
	salt := r.Int64()
	srv := r.String(20)
	peer, err := x25519Decode(r.ByteArray(384))
	if err != nil || !r.Bool() || r.Err != nil || srv != "server" {
		t.Fatalf("bad key packet: %v %v %q", err, r.Err, srv)
	}
	own, _ := newKexKey()
	k, err := deriveSessionKeys(own, peer, false, srv, name, ProtocolVersion, salt, true)
	if err != nil {
		t.Fatal(err)
	}
	digest := k.integrityDigest()
	var w wire.Writer
	w.ByteArray(x25519Encode(own.PublicKey()))
	w.B = append(w.B, digest...)
	c.Send(v778.ServerboundLoginKey, w.B)
	return k, digest
}

// applyOptions778 answers apply_options and turns the client's encryption on.
func applyOptions778(t *testing.T, c *wire.Conn, k *sessionKeys, digest []byte) {
	t.Helper()
	id, body, err := c.ReadPacket()
	if err != nil || id != v778.ClientboundLoginApplyOptions || len(body) != 1 || body[0] != 1 {
		t.Fatalf("apply_options: id %#x body %x err %v", id, body, err)
	}
	c.Send(v778.ServerboundLoginOptionsApplied, nil)
	s2c, c2s := streamIVs(digest)
	c.EnableEncryptionKeys(k.aToB, s2c, k.bToA, c2s)
}

// TestOnlineLogin778 runs a 26.4 online login (X25519 key exchange, setup_compression that only
// announces, login_finished with options) against a fake session server.
func TestOnlineLogin778(t *testing.T) {
	var gotID string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = r.URL.Query().Get("serverId")
		json.NewEncoder(w).Encode(map[string]any{"id": "069a79f444e94726a5befca90e38aaf5", "name": "Steve"})
	}))
	defer fake.Close()
	l := listen(t, Config{OnlineMode: true, SessionServer: fake.URL, CompressionThreshold: 256})
	c := dial(t, l)
	handshake(c, 2)
	loginHello(c, "Steve")
	k, digest := client778(t, c, "Steve")
	applyOptions778(t, c, k, digest)
	if want := k.serverID(); gotID != want || len(gotID) != 40 {
		t.Fatalf("session server got %q, want %q", gotID, want)
	}
	id, body, err := c.ReadPacket()
	if err != nil || id != v778.ClientboundLoginSetupCompression || wire.NewReader(body).VarInt() != 256 {
		t.Fatalf("setup_compression: id %#x err %v", id, err)
	}
	id, body, err = c.ReadPacket() // still uncompressed
	if err != nil || id != v778.ClientboundLoginLoginFinished {
		t.Fatalf("login_finished: id %#x err %v", id, err)
	}
	r := wire.NewReader(body)
	u := r.UUID()
	r.String(16)
	r.VarInt()
	r.UUID()
	if opts := r.Byte(); opts != 2 || r.Err != nil || fmt.Sprintf("%x", u) != "069a79f444e94726a5befca90e38aaf5" {
		t.Fatalf("options %d err %v uuid %x", opts, r.Err, u)
	}
	c.Send(v778.ServerboundLoginLoginAcknowledged, nil)
	c.SetThreshold(256)
	// Configuration starts compressed and encrypted.
	c.NetConn().SetDeadline(time.Now().Add(5 * time.Second))
	if id, _, err = c.ReadPacket(); err != nil {
		t.Fatalf("first configuration packet: %v", err)
	}
}

// A client whose integrity digest is wrong is dropped before the session server is asked.
func TestKeySignatureMismatch(t *testing.T) {
	asked := false
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked = true }))
	defer fake.Close()
	l := listen(t, Config{OnlineMode: true, SessionServer: fake.URL, CompressionThreshold: -1})
	c := dial(t, l)
	handshake(c, 2)
	loginHello(c, "Steve")
	id, _, err := c.ReadPacket()
	if err != nil || id != v778.ClientboundLoginKey {
		t.Fatal(id, err)
	}
	own, _ := newKexKey()
	var w wire.Writer
	w.ByteArray(x25519Encode(own.PublicKey()))
	sig := make([]byte, 32)
	rand.Read(sig)
	w.B = append(w.B, sig...)
	c.Send(v778.ServerboundLoginKey, w.B)
	if !closedSoon(c, 2*time.Second) || asked {
		t.Fatalf("closed / asked the session server: %v", asked)
	}
}

var _ = binary.BigEndian
