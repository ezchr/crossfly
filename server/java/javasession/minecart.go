//go:build crossfly_full

package javasession

import (
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// Entity data of a minecart (VehicleEntity): the hurt time and hurt direction (INT) and damage (FLOAT) the client
// shakes it by. The client draws the block a chest, hopper or TNT minecart carries by itself.
const ()

// minecartWobbling is a minecart, which shakes after a hit.
type minecartWobbling interface {
	MinecartWobble() (hurtTime, hurtDir int, damage float32)
}

// minecartWobbleOf returns the shake state of a minecart, if e is one.
func minecartWobbleOf(e world.Entity) (minecartWobbling, bool) {
	if w, ok := e.(minecartWobbling); ok {
		return w, true
	}
	if b, ok := e.(interface{ Behaviour() entity.Behaviour }); ok {
		w, ok := b.Behaviour().(minecartWobbling)
		return w, ok
	}
	return nil, false
}

// viewMinecart sends how a minecart shakes.
func (s *Session) viewMinecart(e world.Entity, id int32) {
	m, ok := minecartWobbleOf(e)
	if !ok {
		return
	}
	hurt, dir, damage := m.MinecartWobble()
	w := s.packet()
	w.VarInt(id)
	if s.dataEntry(w, edVehicleHurt) {
		w.VarInt(int32(hurt))
	}
	if s.dataEntry(w, edVehicleHurtDir) {
		w.VarInt(int32(dir))
	}
	if s.dataEntry(w, edVehicleDamage) {
		w.Float32(damage)
	}
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)
}

// Entity data of a boat (AbstractBoat): whether the left and right paddles turn (BOOLEAN).
const ()

// viewBoat sends which paddles of a boat turn: the client turns them itself.
func (s *Session) viewBoat(e world.Entity, id int32) {
	b, ok := e.(interface{ BoatPaddles() (left, right bool) })
	if !ok {
		return
	}
	left, right := b.BoatPaddles()
	w := s.packet()
	w.VarInt(id)
	if s.dataEntry(w, edBoatPaddleLeft) {
		w.Bool(left)
	}
	if s.dataEntry(w, edBoatPaddleRight) {
		w.Bool(right)
	}
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)
}
