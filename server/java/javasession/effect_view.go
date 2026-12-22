package javasession

import (
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity/effect"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// update_mob_effect flags.
const (
	effectAmbient = 1
	effectVisible = 2 // particles
	effectIcon    = 4
	effectBlend   = 8 // fade in (vanilla sets it for effects sent to the player itself)
)

// javaEffect is the Java mob_effect id of a Dragonfly effect type.
func javaEffect(t effect.Type) (int32, bool) {
	id, ok := effect.ID(t)
	if !ok || id < 0 || id >= len(mobEffects) || mobEffects[id] < 0 {
		return 0, false
	}
	return mobEffects[id], true
}

// SendEffect shows one of the player's own effects (HUD icon, and the client side of jump boost,
// levitation, slow falling, night vision, blindness, darkness, nausea, haste and mining fatigue).
func (s *Session) SendEffect(e effect.Effect) {
	id, ok := javaEffect(e.Type())
	if !ok {
		return
	}
	if l := s.legacy(); l != nil {
		if id = version.Map(l.mobEffect, id); id < 0 {
			return
		}
	}
	dur := int32(e.Duration() / (time.Second / 20))
	if e.Infinite() {
		dur = -1
	}
	flags := byte(effectIcon | effectBlend)
	if e.Ambient() {
		flags |= effectAmbient
	}
	if !e.ParticlesHidden() {
		flags |= effectVisible
	}
	w := s.packet()
	w.VarInt(selfEntityID)
	w.VarInt(id) // Holder<MobEffect> by registry id
	w.VarInt(int32(e.Level() - 1))
	w.VarInt(dur)
	w.Byte(flags)
	s.queue(v778.ClientboundPlayUpdateMobEffect, w)
}

// SendEffectRemoval removes one of the player's own effects.
func (s *Session) SendEffectRemoval(t effect.Type) {
	id, ok := javaEffect(t)
	if !ok {
		return
	}
	if l := s.legacy(); l != nil {
		if id = version.Map(l.mobEffect, id); id < 0 {
			return
		}
	}
	w := s.packet()
	w.VarInt(selfEntityID)
	w.VarInt(id)
	s.queue(v778.ClientboundPlayRemoveMobEffect, w)
}

// attributeMovementSpeed is minecraft:movement_speed in the minecraft:attribute registry.
var attributeMovementSpeed = v778.BuiltinID("minecraft:attribute", "minecraft:movement_speed")

// SendSpeed sets the player's movement speed. Dragonfly's speed already holds sprinting (x1.3) and
// the speed and slowness effects, so it is sent as the base value without modifiers: the client
// then drops its own sprint modifier (handleUpdateAttributes clears modifiers) and moves at
// exactly Dragonfly's speed, which a vanilla client also does between sprint toggles.
func (s *Session) SendSpeed(speed float64) {
	s.enchAttrs.speed, s.enchAttrs.speedSet = speed, true
	s.writeSpeed()
}

// writeSpeed sends the speed SendSpeed was last given, with the Soul Speed boost while it is in
// effect (enchant_attributes.go).
func (s *Session) writeSpeed() {
	speed := s.enchAttrs.speed * soulSpeedFactor(s.enchAttrs.soulSpeed)
	attr := attributeMovementSpeed
	if l := s.legacy(); l != nil {
		if attr = version.Map(l.attribute, attr); attr < 0 {
			return
		}
	}
	w := s.packet()
	w.VarInt(selfEntityID)
	w.VarInt(1)
	w.VarInt(attr)
	w.Float64(speed)
	w.VarInt(0) // modifiers
	s.queue(v778.ClientboundPlayUpdateAttributes, w)
}

// LivingEntity metadata (26.3): after Entity's 0-7 come flags 8, health 9, effect particles 10,
// effect ambience 11, arrows 12, stingers 13, sleeping position 14.
const (
	poseStandingID = 0
	poseSleepingID = 2
)

// writeLivingFxData appends another living entity's effect particles (what the Java client shows
// as the swirls around a player with effects) and, for a sleeping player, the sleeping pose and
// bed position to a set_entity_data body. Hook: self.go, ViewEntityState, before
// w.Byte(0xff): s.writeLivingFxData(w, e)
func (s *Session) writeLivingFxData(w *wire.Writer, e world.Entity) {
	if eb, ok := e.(interface{ Effects() []effect.Effect }); ok {
		effects := eb.Effects()
		n, ambient := 0, true
		for _, ef := range effects {
			if !ef.ParticlesHidden() {
				n++
				ambient = ambient && ef.Ambient()
			}
		}
		if s.dataEntry(w, edLivingEffectParticles) {
			w.VarInt(int32(n))
			for _, ef := range effects {
				if ef.ParticlesHidden() {
					continue
				}
				// MobEffect.createParticleOptions: entity_effect in the effect's colour, alpha 38
				// for ambient (beacon) effects.
				c := ef.Type().RGBA()
				a := int32(255)
				if ef.Ambient() {
					a = 38
				}
				w.VarInt(s.particleID(ptEntityEffect))
				w.Int32(a<<24 | rgb(c))
			}
		}
		if s.dataEntry(w, edLivingEffectAmbience) {
			w.Bool(n > 0 && ambient)
		}
	}
	if pos, sleeping, ok := sleepingIn(e); ok {
		if s.dataEntry(w, edLivingSleepingPos) {
			w.Bool(sleeping)
			if sleeping {
				w.Position(pos[0], pos[1], pos[2])
			}
		}
		if sleeping {
			// Overrides the pose ViewEntityState wrote: later entries win.
			if s.dataEntry(w, edEntityPose) {
				w.VarInt(poseSleepingID)
			}
		}
	}
}

// sleepingIn is the bed e sleeps in; ok is false for an entity that never sleeps in one.
func sleepingIn(e world.Entity) (pos cube.Pos, sleeping, ok bool) {
	if sl, is := e.(interface{ Sleeping() (cube.Pos, bool) }); is {
		pos, sleeping = sl.Sleeping()
		return pos, sleeping, true
	}
	if m, is := mobAs[mobSleeper](e); is {
		pos, sleeping = m.SleepingBed()
		return pos, sleeping, true
	}
	return pos, false, false
}

// mobSleeper is a mob that sleeps in beds (a villager).
type mobSleeper interface {
	SleepingBed() (cube.Pos, bool)
}

// sleeperPos is where a Java client is told a mob is: a sleeping one in the middle of its bed's head
// (LivingEntity.setPosToBed), from which the client moves the body towards the foot itself. Bedrock
// mobs lie further down the bed.
func sleeperPos(e world.Entity, pos mgl64.Vec3) mgl64.Vec3 {
	if m, ok := mobAs[mobSleeper](e); ok {
		if bed, ok := m.SleepingBed(); ok {
			return mgl64.Vec3{float64(bed[0]) + 0.5, float64(bed[1]) + 0.6875, float64(bed[2]) + 0.5}
		}
	}
	return pos
}
