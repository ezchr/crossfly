package server

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"

	v778 "github.com/df-mc/dragonfly/server/java/protocol/v778"
	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

// TestVanillaKeyExchange checks the 26.4 key exchange against a vanilla 26.4 server in online
// mode (MCJAVA_VANILLA778=host:port). Vanilla checks the integrity digest before asking the
// session server, so with a bad digest it closes with a protocol error; with a good one it asks the
// session server about a player without an account and refuses with "Failed to verify username".
func TestVanillaKeyExchange(t *testing.T) {
	addr := os.Getenv("MCJAVA_VANILLA778")
	if addr == "" {
		t.Skip("MCJAVA_VANILLA778 not set")
	}
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	nc.SetDeadline(time.Now().Add(20 * time.Second))
	c := wire.NewConn(nc)
	defer c.Close()
	handshake(c, 2)
	loginHello(c, "KexCheck")
	client778(t, c, "KexCheck")
	id, body, err := c.ReadPacket()
	if err != nil {
		t.Fatalf("vanilla closed the connection (bad digest?): %v", err)
	}
	if id != v778.ClientboundLoginLoginDisconnect {
		t.Fatalf("got packet %#x", id)
	}
	msg := wire.NewReader(body).String(262144)
	t.Logf("vanilla: %s", msg)
	if !strings.Contains(msg, "unverified_username") && !strings.Contains(msg, "verify username") {
		t.Fatalf("unexpected disconnect: %s", msg)
	}
}
