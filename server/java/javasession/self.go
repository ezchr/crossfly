package javasession

import (
	"github.com/ezchr/go-mcjava/wire"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/go-gl/mathgl/mgl64"
)

// Java sends health and food in one packet; keep the last of each.
type vitals struct {
	health, saturation float64
	food               int
	absorption         float64 // last sent; golden hearts are entity data, not set_health
	absorptionSent     bool
	maxHealth          float64 // last sent; the minecraft:max_health attribute (max_health.go)
	maxHealthSent      bool
}

// Player entity data: absorption (Player.DATA_PLAYER_ABSORPTION_ID, a FLOAT), the golden hearts.
const ()

// SendHealth ...
func (s *Session) SendHealth(health, maxHealth, absorption float64) {
	s.vitalsMu.Lock()
	s.vitals.health = health
	sendMax := !s.vitals.maxHealthSent || s.vitals.maxHealth != maxHealth
	s.vitals.maxHealth, s.vitals.maxHealthSent = maxHealth, true
	v := s.vitals
	sendAbs := !s.vitals.absorptionSent || s.vitals.absorption != absorption
	s.vitals.absorption, s.vitals.absorptionSent = absorption, true
	s.vitalsMu.Unlock()
	if sendMax {
		// Before the health: the client clamps the health to the maximum it has.
		s.writeMaxHealth(maxHealth)
	}
	s.sendVitals(v)
	if sendAbs {
		w := s.packet()
		w.VarInt(selfEntityID)
		if s.dataEntry(w, edPlayerAbsorption) {
			w.Float32(float32(absorption))
		}
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
	}
}

// SendFood ...
func (s *Session) SendFood(food int, saturation, exhaustion float64) {
	s.vitalsMu.Lock()
	s.vitals.food, s.vitals.saturation = food, saturation
	v := s.vitals
	s.vitalsMu.Unlock()
	s.sendVitals(v)
}

func (s *Session) sendVitals(v vitals) {
	w := s.packet()
	w.Float32(float32(v.health))
	w.VarInt(int32(v.food))
	w.Float32(float32(v.saturation))
	s.queue(v778.ClientboundPlaySetHealth, w)
}

// SendExperience ...
func (s *Session) SendExperience(level int, progress float64) {
	w := s.packet()
	w.Float32(float32(progress))
	w.VarInt(int32(level))
	w.VarInt(0) // total experience is only shown on the death screen
	s.queue(v778.ClientboundPlaySetExperience, w)
}

// SendGameMode ...
func (s *Session) SendGameMode(c session.Controllable) {
	w := s.packet()
	w.Byte(3) // change game mode
	w.Float32(float32(gameModeID(c.GameMode())))
	s.queue(v778.ClientboundPlayGameEvent, w)
	s.updateSelfGameMode(gameModeID(c.GameMode()))
	s.SendAbilities(c)
}

// SendAbilities ...
func (s *Session) SendAbilities(c session.Controllable) {
	gm := c.GameMode()
	var flags byte
	if !gm.AllowsTakingDamage() {
		flags |= 1 // invulnerable
	}
	if c.Flying() {
		flags |= 2
	}
	if gm.AllowsFlying() {
		flags |= 4
	}
	if gm.CreativeInventory() {
		flags |= 8 // instant break
	}
	w := s.packet()
	w.Byte(flags)
	w.Float32(0.05) // flying speed
	w.Float32(0.1)  // walking speed (field of view)
	s.queue(v778.ClientboundPlayPlayerAbilities, w)
}

// SendRespawn is called when the player respawns. It takes the Java client off its death screen;
// in the same dimension the client keeps its chunks. A respawn in another world is followed by
// switchWorld on the next tick.
func (s *Session) SendRespawn(pos mgl64.Vec3, c session.Controllable) {
	s.closeWindowsAfterRespawn()
	s.writeRespawn(s.dim, c, 0)
	rot := c.Rotation()
	s.teleport(pos[0], pos[1], pos[2], float32(rot.Yaw()), float32(rot.Pitch()))
	// Like vanilla's sendLevelInfo: the client waits on "Loading terrain" until this event.
	p := s.packet()
	p.Byte(13) // start waiting for level chunks
	p.Float32(0)
	s.queue(v778.ClientboundPlayGameEvent, p)
	s.resendLevelInfo()
	s.resendInventory()
	s.SendAbilities(c)
	// The respawn makes the client a new player entity, without the entity data of the old one:
	// the skin layers (else the own skin is drawn flat), the attributes (maximum health, armour)
	// and the health and absorption are sent again: the player's health went to the old entity
	// before this respawn, and a new one starts at 20 of its maximum.
	s.sendSkinParts(selfEntityID, s.jp.Info.SkinParts)
	s.newPlayerEntity()
	s.SendHealth(c.Health(), c.MaxHealth(), c.Absorption())
}

// SendPlayerSpawn is the player's own spawn point; Java shows nothing for it.
func (s *Session) SendPlayerSpawn(mgl64.Vec3) {}

// ViewWorldSpawn ...
func (s *Session) ViewWorldSpawn(pos cube.Pos) {
	w := s.packet()
	w.String(s.dim)
	w.Position(pos[0], pos[1], pos[2])
	w.Float32(0)
	w.Float32(0)
	s.queue(v778.ClientboundPlaySetDefaultSpawnPosition, w)
}

// Entity data (metadata) for the shared entity flags and pose.
const (
	poseStanding  = 0
	poseSwimming  = v778.PoseSwimming
	poseCrouching = v778.PoseCrouching
	poseSleeping  = v778.PoseSleeping
	poseFallFly   = 1
)

// stateful is what ViewEntityState reads from an entity.
type stateful interface {
	Sneaking() bool
	Sprinting() bool
	Swimming() bool
	Gliding() bool
}

// ViewEntityHealth sends a mob's health when it changed (server/mob calls it on the viewers that have
// it): a mob gets its health from its definition only when it first ticks, after it was shown, and it
// heals without being hurt, so the health sent with its other data would otherwise stay behind.
func (s *Session) ViewEntityHealth(e world.Entity) {
	if e.H() == s.ent {
		return
	}
	if id, ok := s.entityID(e); ok {
		s.viewMobData(e, id)
	}
}

// ViewEntityState sends another entity's flags (crouching, sprinting...) and pose.
func (s *Session) ViewEntityState(e world.Entity) {
	if e.H() == s.ent {
		s.viewSelfFlags(e) // the client knows its own state, but not that it is invisible
		return
	}
	id, ok := s.entityID(e)
	if !ok {
		return
	}
	if p, ok := e.(*player.Player); ok {
		s.viewPlayerNameTag(p)
		s.viewPlayerScale(p, id) // player_scale.go
	}
	if isTextEntity(e) {
		s.viewTextDisplay(e, id, false)
		return
	}
	s.viewCustomName(e, id)
	s.viewArmourStand(e, id)
	s.viewMinecart(e, id)
	s.viewBoat(e, id)
	s.viewEndCrystal(e, id)   // its beam (endcrystal.go)
	s.refreshModel(e, id)     // a new scale or model (entitymodel.go)
	s.viewMobData(e, id)      // mob flags, health, baby, variants... (mobdata.go)
	s.viewMobEquipment(e, id) // saddle and body armour
	s.viewLeash(e, id)        // the lead it is tied with (mob_leash.go)
	_, isStateful := e.(stateful)
	_, isLiving := mobAs[mobHealth](e)
	if !isStateful && !isLiving {
		return // an item, a projectile, a display stand-in: no shared flags of its own
	}
	// Players have all of these; mobs (mob_iface.go) any of them.
	var flags byte
	pose := int32(poseStanding)
	if mobBool(e, mobSneaking.Sneaking) {
		flags |= 0x02
		pose = poseCrouching
	}
	if mobBool(e, (interface{ Sprinting() bool }).Sprinting) {
		flags |= 0x08
	}
	if mobBool(e, (interface{ Swimming() bool }).Swimming) {
		flags |= 0x10
		pose = poseSwimming
	}
	if mobBool(e, (interface{ Gliding() bool }).Gliding) {
		flags |= 0x80
		pose = poseFallFly
	}
	if p, ok := mobFlagPose(e); ok { // a warden roaring, a breeze shooting (mobdata_boss.go)
		pose = p
	}
	if onFire(e) {
		flags |= 0x01
	}
	if mobBool(e, (interface{ Invisible() bool }).Invisible) || isGhost(e) {
		flags |= 0x20
	}
	if m := entityModelFor(e); m != nil && len(m.Parts) > 0 {
		// Drawn as a model of item displays (entitymodel.go): its stand-in stays invisible, or
		// any later state (angry, on fire, hurt) shows the stand-in (a rabbit under a Gubby).
		flags |= flagInvisible
	}
	w := s.packet()
	w.VarInt(id)
	if s.dataEntry(w, edEntitySharedFlags) {
		w.Byte(flags)
	}
	if s.dataEntry(w, edEntityPose) {
		w.VarInt(pose)
	}
	if u, ok := mobAs[mobUsing](e); ok && s.sentIs(id, "LivingEntity") { // a boat has items in use too
		// LivingEntity.DATA_LIVING_ENTITY_FLAGS: using the main-hand item draws a bow (a skeleton
		// aiming), raises a shield or plays eating.
		if s.dataEntry(w, edLivingFlags) {
			// 0x01: using an item, 0x02: the one in the off hand (a shield raised there, the usual place).
			off := mobBool(e, (interface{ UsingOffHand() bool }).UsingOffHand)
			w.Byte(bit(u.UsingItem() || off, 0x01) | bit(off, 0x02))
		}
	}
	if s.sentIs(id, "LivingEntity") {
		s.writeLivingFxData(w, e)
	}
	s.writeTicksFrozen(w, e)
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)
}

// onFire reports whether e burns (OnFireDuration, which players, entity.Ent and mobs have).
func onFire(e world.Entity) bool {
	f, ok := mobAs[interface{ OnFireDuration() time.Duration }](e)
	return ok && f.OnFireDuration() > 0
}

// viewSelfFlags sends the player their own entity flags, as vanilla servers do: the client keeps its
// own sneaking and sprinting, but learns only this way that it is invisible (which hides its body
// and its arm in first person).
func (s *Session) viewSelfFlags(e world.Entity) {
	var flags byte
	if st, ok := e.(stateful); ok {
		if st.Sneaking() {
			flags |= 0x02
		}
		if st.Sprinting() {
			flags |= 0x08
		}
		if st.Swimming() {
			flags |= 0x10
		}
		if st.Gliding() {
			flags |= 0x80
		}
	}
	if onFire(e) {
		flags |= 0x01
	}
	if inv, ok := e.(interface{ Invisible() bool }); ok && inv.Invisible() {
		flags |= 0x20
	}
	w := s.packet()
	w.VarInt(selfEntityID)
	if s.dataEntry(w, edEntitySharedFlags) {
		w.Byte(flags)
	}
	s.writeTicksFrozen(w, e)
	w.Byte(0xff)
	s.queue(v778.ClientboundPlaySetEntityData, w)
}

// writeTicksFrozen writes Entity.DATA_TICKS_FROZEN (7): the client draws the powder snow frost overlay and
// shakes the entity from it.
func (s *Session) writeTicksFrozen(w *wire.Writer, e world.Entity) {
	f, ok := mobAs[interface{ FreezeTicks() int }](e)
	if !ok {
		return
	}
	if s.dataEntry(w, edEntityTicksFrozen) {
		w.VarInt(int32(f.FreezeTicks()))
	}
}
