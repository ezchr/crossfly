package javasession

import (
	"math"
	"sync"

	"github.com/df-mc/dragonfly/server/player"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
)

// Bedrock draws a player at its scale from the entity data; a Java client (1.20.5 and later) takes
// it from the minecraft:scale attribute, which also scales its hitbox and name above it. Players
// at scale 1 send nothing; one that was scaled gets 1 again when it goes back.

// attributeScale is minecraft:scale in the minecraft:attribute registry.
var attributeScale = v778.BuiltinID("minecraft:attribute", "minecraft:scale")

// playerScales holds the scale last sent for each player entity id that is not at scale 1.
type playerScales struct {
	mu   sync.Mutex
	sent map[int32]float64
}

// javaScale is s within the range of the Java attribute (0.0625-16).
func javaScale(s float64) float64 {
	if math.IsNaN(s) {
		return 1
	}
	return min(max(s, 0.0625), 16)
}

// scaleToSend reports the scale to send for entity id now at scale s, if it must be sent.
func (ps *playerScales) scaleToSend(id int32, s float64) (float64, bool) {
	s = javaScale(s)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	last, ok := ps.sent[id]
	if !ok {
		last = 1
	}
	if s == last {
		return 0, false
	}
	if s == 1 {
		delete(ps.sent, id)
	} else {
		if ps.sent == nil {
			ps.sent = map[int32]float64{}
		}
		ps.sent[id] = s
	}
	return s, true
}

// forget drops what was sent for id: the entity went from the client, which starts it at 1.
func (ps *playerScales) forget(id int32) {
	ps.mu.Lock()
	delete(ps.sent, id)
	ps.mu.Unlock()
}

// viewPlayerScale sends p's scale as the base value of minecraft:scale when it changed.
func (s *Session) viewPlayerScale(p *player.Player, id int32) {
	sc, ok := s.pScales.scaleToSend(id, p.Scale())
	if !ok {
		return
	}
	attr := attributeScale
	if l := s.legacy(); l != nil {
		if attr = version.Map(l.attribute, attr); attr < 0 {
			return
		}
	}
	w := s.packet()
	w.VarInt(id)
	w.VarInt(1)
	w.VarInt(attr)
	w.Float64(sc)
	w.VarInt(0) // modifiers
	s.queue(v778.ClientboundPlayUpdateAttributes, w)
}
