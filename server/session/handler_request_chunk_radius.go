package session

import (
	"fmt"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// ChunkRadiusForDevice, when set, caps the view distance of a Bedrock player by the device they
// play on, so that weak devices can be sent fewer chunks than strong ones. It only ever lowers the
// server's maximum: ok false, or a radius above it, leaves the maximum. Set it before the server
// starts; it applies to every view-distance request.
var ChunkRadiusForDevice func(protocol.DeviceOS) (radius int, ok bool)

// maxRadius is the most chunks this session is sent around its player: the server's maximum, or
// less for its device (ChunkRadiusForDevice).
func (s *Session) maxRadius() int32 {
	m := s.maxChunkRadius
	if ChunkRadiusForDevice != nil && s.conn != nil {
		if r, ok := ChunkRadiusForDevice(s.conn.ClientData().DeviceOS); ok && r > 0 && int32(r) < m {
			m = int32(r)
		}
	}
	return m
}

// RequestChunkRadiusHandler handles the RequestChunkRadius packet.
type RequestChunkRadiusHandler struct {
	// seen: the session sent a request before. exempt: one of this machine's own services, not
	// checked for bedrocktool (toolcheck.go).
	seen, exempt bool
}

// Handle ...
func (h *RequestChunkRadiusHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.RequestChunkRadius)
	if h.toolCheck(pk, s) {
		return nil
	}

	if pk.ChunkRadius < 0 {
		return fmt.Errorf("chunk radius must not be negative, but got %v", pk.ChunkRadius)
	}

	radius := min(max(pk.ChunkRadius, 1), s.maxRadius())
	s.writePacket(&packet.ChunkRadiusUpdated{ChunkRadius: radius})
	s.chunksDirty.Store(true)
	if radius == s.chunkRadius {
		return nil
	}
	s.chunkRadius = radius
	s.chunkLoader.ChangeRadius(tx, int(radius))
	s.sendChunkPublisher(cube.PosFromVec3(c.Position()))
	return nil
}
