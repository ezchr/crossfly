package server

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"

	v778 "github.com/df-mc/dragonfly/server/java/protocol/v778"
	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

// authenticate778 is the Java 26.4 (778) online login: the X25519 key exchange (keyexchange.go),
// the session server check, then apply_options turns encryption on.
func (l *Listener) authenticate778(c *wire.Conn, name string, deadline time.Time) (Profile, error) {
	priv, err := newKexKey()
	if err != nil {
		return Profile{}, err
	}
	var sb [8]byte
	rand.Read(sb[:])
	salt := int64(binary.BigEndian.Uint64(sb[:]))
	var w wire.Writer
	w.Int64(salt)
	w.String(serverName)
	w.ByteArray(x25519Encode(priv.PublicKey()))
	w.Bool(true) // should authenticate
	if err := c.Send(v778.ClientboundLoginKey, w.B); err != nil {
		return Profile{}, err
	}
	id, body, err := c.ReadPacket()
	if err != nil {
		return Profile{}, err
	}
	if id != v778.ServerboundLoginKey {
		return Profile{}, fmt.Errorf("login: expected key, got %#x", id)
	}
	r := wire.NewReader(body)
	peerKey := r.ByteArray(256 + 128)
	sig := r.Rest()
	if r.Err != nil {
		return Profile{}, r.Err
	}
	if len(sig) != 32 {
		return Profile{}, errors.New("login: bad key signature length")
	}
	peer, err := x25519Decode(peerKey)
	if err != nil {
		return Profile{}, err
	}
	k, err := deriveSessionKeys(priv, peer, true, serverName, name, ProtocolVersion, salt, true)
	if err != nil {
		return Profile{}, err
	}
	digest := k.integrityDigest()
	if !hmac.Equal(digest, sig) {
		return Profile{}, errors.New("login: key exchange signature mismatch")
	}
	s2c, c2s := streamIVs(digest)

	var ip string
	if l.cfg.PreventProxyConnections {
		ip, _, _ = net.SplitHostPort(c.NetConn().RemoteAddr().String())
	}
	prof, err := l.limitedHasJoined(name, k.serverID(), ip, deadline)
	if errors.Is(err, errAuthBusy) {
		l.loginDisconnect(c, "The server is busy logging players in. Please try again in a minute.")
		return Profile{}, err
	}
	if err != nil {
		msg := "Failed to verify username!"
		if l.cfg.AuthFailedMessage != nil {
			msg = l.cfg.AuthFailedMessage(name)
		}
		l.loginDisconnect(c, msg)
		return Profile{}, err
	}
	if err := c.Send(v778.ClientboundLoginApplyOptions, []byte{1}); err != nil { // encryption
		return Profile{}, err
	}
	if id, _, err = c.ReadPacket(); err != nil {
		return Profile{}, err
	}
	if id != v778.ServerboundLoginOptionsApplied {
		return Profile{}, fmt.Errorf("login: expected options_applied, got %#x", id)
	}
	if err := c.EnableEncryptionKeys(k.bToA, c2s, k.aToB, s2c); err != nil {
		return Profile{}, err
	}
	return prof, nil
}
