package javasession

import (
	"github.com/ezchr/go-mcjava/play"
	"math"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/go-gl/mathgl/mgl64"
)

// damageGeneric is minecraft:generic in the damage_type registry.
var damageGeneric = v778.RegistryID("minecraft:damage_type", "minecraft:generic")

// LivingEntity.DATA_HEALTH_ID, a FLOAT.
const dataLivingHealth = 9

// Java entity type ids (minecraft:entity_type protocol ids in Mojang's registries.json).
var entityTypePlayer = v778.BuiltinID("minecraft:entity_type", "minecraft:player") // 26.4 numbering; s.ver.Builtin maps it per client

// entityID returns the Java entity id this client knows e by.
func (s *Session) entityID(e world.Entity) (int32, bool) {
	if e.H() == s.ent {
		return selfEntityID, true
	}
	s.entMu.Lock()
	defer s.entMu.Unlock()
	id, ok := s.entityIDs[e.H()]
	return id, ok
}

func (s *Session) addEntityID(e world.Entity) int32 {
	s.entMu.Lock()
	defer s.entMu.Unlock()
	if id, ok := s.entityIDs[e.H()]; ok {
		return id
	}
	s.nextEntityID++
	if s.nextEntityID == selfEntityID {
		s.nextEntityID++
	}
	id := s.nextEntityID
	s.entityIDs[e.H()] = id
	if e.H().Type().EncodeEntity() == dragonID {
		// The client numbers the dragon's part entities after it (EnderDragon.setId):
		// no other entity may get those ids, or attacking a part would hit it.
		for range dragonParts {
			if s.nextEntityID++; s.nextEntityID == selfEntityID {
				s.nextEntityID++
			}
		}
	}
	return id
}

func (s *Session) removeEntityID(e world.Entity) (int32, bool) {
	s.entMu.Lock()
	defer s.entMu.Unlock()
	id, ok := s.entityIDs[e.H()]
	delete(s.entityIDs, e.H())
	delete(s.tracks, id)
	delete(s.textModelIDs, id)
	return id, ok
}

// ownerID is the Java id of the entity that cast or shot e (a fishing hook's player), if this
// client knows it.
func (s *Session) ownerID(e world.Entity) (int32, bool) {
	var owner *world.EntityHandle
	if o, ok := mobAs[projectileOwner](e); ok {
		owner = o.Owner()
	} else if o, ok := e.(interface{ ProjectileOwner() *world.EntityHandle }); ok {
		owner = o.ProjectileOwner()
	}
	if owner == nil {
		return 0, false
	}
	if owner == s.ent {
		return selfEntityID, true
	}
	s.entMu.Lock()
	defer s.entMu.Unlock()
	id, ok := s.entityIDs[owner]
	return id, ok
}

// entityYaws are the Java body and head yaw of e: a mob's own body and head rotation when it has
// them (BodyYaw, HeadYaw), else its yaw for both. Bedrock boats face 90 degrees off Java's.
func entityYaws(e world.Entity, rot cube.Rotation) (body, head float64) {
	body, head = rot.Yaw(), rot.Yaw()
	if b, ok := mobAs[mobBodyYaw](e); ok {
		body = b.BodyYaw()
	}
	if h, ok := mobAs[mobHeadYaw](e); ok {
		head = h.HeadYaw()
	}
	if isBoat(e) {
		body, head = body-90, head-90
	}
	return body, head
}

// tabName is a name the Java client accepts in the tab list (at most 16 characters).
func tabName(n string) string {
	r := []rune(n)
	if len(r) > 16 {
		r = r[:16]
	}
	return string(r)
}

// ViewEntity shows an entity that came into view.
func (s *Session) ViewEntity(e world.Entity) {
	if e.H() == s.ent {
		return
	}
	s.entMu.Lock()
	hidden := s.hiddenEnts[e.H()]
	s.entMu.Unlock()
	if hidden {
		return
	}
	p, ok := e.(*player.Player)
	if !ok {
		s.viewOtherEntity(e)
		return
	}
	if s.deferForSkin(p) {
		return
	}
	id := s.addEntityID(e)
	u := p.UUID()

	// Tab list entry first: the client needs the profile to spawn a player entity.
	s.showTabFor(p)

	pos, rot := p.Position(), p.Rotation()
	w := s.packet()
	w.VarInt(id)
	w.UUID(u)
	w.VarInt(s.ver.Builtin("minecraft:entity_type", entityTypePlayer))
	w.Float64(pos[0])
	w.Float64(pos[1])
	w.Float64(pos[2])
	w.LpVec3(0, 0, 0)
	w.Angle(float32(rot.Pitch()))
	w.Angle(float32(rot.Yaw()))
	w.Angle(float32(rot.Yaw())) // head
	w.VarInt(0)
	s.queue(v778.ClientboundPlayAddEntity, w)
	s.setTrack(id, pos, rot)
	s.viewPlayerNameTag(p)
	s.viewGhost(p)
	s.sendSkinParts(id, skinPartsOf(u)) // else the outer skin layer is not drawn: a flat skin
	// Its state as it is now (invisible, sneaking, on fire...): a player that came into view
	// already invisible was drawn with its skin until its state next changed.
	s.ViewEntityState(p)
	s.noteRiding(e)
	s.viewLeashHolder(e, id) // mob_leash.go
}

// StopShowingEntity hides e from this player for good (player.HideEntity): it goes from their
// screen and is not shown again until StartShowingEntity.
func (s *Session) StopShowingEntity(e world.Entity) {
	if e.H() == s.ent {
		return
	}
	s.entMu.Lock()
	if s.hiddenEnts == nil {
		s.hiddenEnts = map[*world.EntityHandle]bool{}
	}
	s.hiddenEnts[e.H()] = true
	s.entMu.Unlock()
	s.HideEntity(e)
}

// StartShowingEntity shows e again after StopShowingEntity.
func (s *Session) StartShowingEntity(e world.Entity) {
	s.entMu.Lock()
	hidden := s.hiddenEnts[e.H()]
	delete(s.hiddenEnts, e.H())
	s.entMu.Unlock()
	if hidden {
		s.ViewEntity(e)
	}
}

// HideEntity removes an entity that left view.
func (s *Session) HideEntity(e world.Entity) {
	if e.H() == s.ent {
		return
	}
	s.entMu.Lock()
	delete(s.deferred, e.H()) // a deferred spawn that has not happened yet is called off
	s.entMu.Unlock()
	id, ok := s.removeEntityID(e)
	if !ok {
		return
	}
	s.hideModel(id)
	s.hideNameDisplay(id)
	s.forgetCustomName(id)
	w := s.packet()
	w.VarInt(1)
	w.VarInt(id)
	s.queue(v778.ClientboundPlayRemoveEntities, w)
	s.hideGhost(e)
	s.forgetEntityText(e)
	s.forgetRiding(e.H())
	s.forgetLeash(e.H(), id) // mob_leash.go
	s.hideMobBossBarOf(e.H())
	if p, ok := e.(*player.Player); ok {
		s.hideTabFor(p.UUID()) // online players stay listed
	}
}

// EntityUpdateInterval is how many ticks apart vanilla sends the movement of the Java entity type e
// is shown as (EntityType.updateInterval): 3 for most mobs, 2 for allays. The client spreads each
// move over as many ticks (SteppedInterpolationHandler), so movement sent more often only queues up
// on its side. Entities drawn with displays (a text display stand-in, or a model of item displays)
// are sent every tick, as displays are.
func (s *Session) EntityUpdateInterval(e world.Entity) int {
	name := bedrockName(e)
	entityModelsMu.RLock()
	_, model := entityModels[name]
	entityModelsMu.RUnlock()
	if model {
		return 1
	}
	typ, _ := javaTypeName(e)
	switch typ {
	case "minecraft:text_display", "minecraft:item_display", "minecraft:block_display":
		return 1
	case "minecraft:allay", "minecraft:player", "minecraft:mannequin", "minecraft:evoker_fangs":
		return 2
	}
	return 3
}

// ViewEntityMovement moves another entity to an absolute position.
func (s *Session) ViewEntityMovement(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	if e.H() == s.ent || s.drivenBySelf(e) {
		return // the client moves itself (and the vehicle it drives)
	}
	s.positionSync(e, pos, rot, onGround)
}

// ViewEntityMovementOver is ViewEntityMovement for a move made over ticks ticks since the move
// before it was shown (the mob package's Java viewer). On 26.3 the move says so (a one-step
// PositionPath, as ServerEntity sends it): the client plays it over those ticks, instead of over
// the update interval of the entity's type, so moves sent off the interval (a mob pushed every
// tick) do not pile up on its side.
func (s *Session) ViewEntityMovementOver(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool, ticks int) {
	if e.H() == s.ent || s.drivenBySelf(e) {
		return
	}
	s.positionSyncOver(e, pos, rot, onGround, ticks)
}

// ViewEntityDisplacement is a server-made move (knockback correction, pushing).
func (s *Session) ViewEntityDisplacement(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	if e.H() == s.ent {
		s.teleport(pos[0], pos[1], pos[2], float32(rot.Yaw()), float32(rot.Pitch()))
		return
	}
	s.positionSync(e, pos, rot, onGround)
}

// ViewEntityTeleport moves an entity instantly.
func (s *Session) ViewEntityTeleport(e world.Entity, pos mgl64.Vec3) {
	rot := e.Rotation()
	if e.H() == s.ent {
		s.teleport(pos[0], pos[1], pos[2], float32(rot.Yaw()), float32(rot.Pitch()))
		return
	}
	s.positionSync(e, pos, rot, false)
}

// track is what the client last knew about an entity's position: the base its 26.3 delta packets
// are relative to (VecDeltaCodec), the last rotation bytes and when it last got a full sync.
type track struct {
	base           mgl64.Vec3
	yaw, pitch, hd byte
	sinceSync      int
	synced         bool
	// lastMove is when the last delta move was sent (moveTicks: how many ticks the next one spans).
	lastMove time.Time
}

// moveClock is the time moves are measured with (a test sets it).
var moveClock = time.Now

// moveTicks is how many ticks a move sent now spans, the last one sent at last: the ticks between
// them, at least 1 and at most interval (the entity type's update interval). A first move, or one
// after a pause, spans the full interval, as vanilla's every-interval moves do.
func moveTicks(last, now time.Time, interval int) int {
	if last.IsZero() {
		return interval
	}
	n := int((now.Sub(last) + time.Second/40) / (time.Second / 20))
	return max(1, min(n, interval))
}

func encodeDelta(v float64) int64 { return int64(math.Floor(v*4096 + 0.5)) }

// positionSync moves another entity: a delta move (move_entity_pos/_pos_rot/_rot) when it fits,
// else a full entity_position_sync, which vanilla also sends every 60 moves to undo drift.
func (s *Session) positionSync(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	s.positionSyncOver(e, pos, rot, onGround, 0)
}

// positionSyncOver is positionSync for a move made over ticks ticks (0: the entity type's update
// interval, a linear path).
func (s *Session) positionSyncOver(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool, ticks int) {
	id, ok := s.entityID(e)
	if !ok {
		return
	}
	body, head := entityYaws(e, rot)
	if ticks == 0 {
		if _, ok := e.(*player.Player); ok {
			// Players move whenever their client says so, mostly every tick, but the 26.3 client
			// plays a linear move over the player type's update interval (2 ticks,
			// SteppedInterpolationHandler) and queues the rest: moves sent every tick then pile up
			// to twice real time, and others are shown about 2 ticks late and catch up in jerks.
			// The move says how many ticks it really spans instead.
			if iv := s.EntityUpdateInterval(e); iv > 1 {
				ticks = -iv // syncEntitySteps works the ticks out
			}
		}
	}
	s.syncEntitySteps(id, pos, cube.Rotation{body, rot.Pitch()}, head, onGround, ticks)
	s.moveModel(id, pos, rot, onGround) // the parts of its model, if it has one (entitymodel.go)
}

// syncEntity is positionSync for the entity the client knows by id, its head turned as its body.
func (s *Session) syncEntity(id int32, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	s.syncEntityHead(id, pos, rot, rot.Yaw(), onGround)
}

// syncEntityHead is syncEntity with the head yaw apart from the body's (rot): rotate_head carries
// the head, the move packets the body.
func (s *Session) syncEntityHead(id int32, pos mgl64.Vec3, rot cube.Rotation, headYaw float64, onGround bool) {
	s.syncEntitySteps(id, pos, rot, headYaw, onGround, 0)
}

// syncEntitySteps is syncEntityHead for a move made over ticks ticks: a 26.3 delta move then
// carries a one-step path of that many ticks. 0 sends a linear one.
func (s *Session) syncEntitySteps(id int32, pos mgl64.Vec3, rot cube.Rotation, headYaw float64, onGround bool, ticks int) {
	yaw, pitch, head := angleByte(rot.Yaw()), angleByte(rot.Pitch()), angleByte(headYaw)
	s.entMu.Lock()
	t := s.tracks[id]
	if t == nil {
		t = &track{}
		s.tracks[id] = t
	}
	var d [3]int64
	fits := t.synced && t.sinceSync < 60
	for i := range d {
		d[i] = encodeDelta(pos[i]) - encodeDelta(t.base[i])
		if d[i] < math.MinInt16 || d[i] > math.MaxInt16 {
			fits = false
		}
	}
	moved := d[0] != 0 || d[1] != 0 || d[2] != 0
	if ticks < 0 { // -interval: the ticks since the last move, at most the interval
		now := moveClock()
		ticks = moveTicks(t.lastMove, now, -ticks)
		if moved {
			t.lastMove = now
		}
	}
	turned := yaw != t.yaw || pitch != t.pitch
	headTurned := head != t.hd
	if fits {
		t.sinceSync++
		for i := range d {
			if d[i] != 0 { // the client's VecDeltaCodec.decode
				t.base[i] = float64(encodeDelta(t.base[i])+d[i]) / 4096
			}
		}
	} else {
		t.base, t.sinceSync, t.synced = pos, 0, true
	}
	t.yaw, t.pitch, t.hd = yaw, pitch, head
	s.entMu.Unlock()

	if s.is262() {
		s.positionSync262(id, fits, moved, turned, headTurned, d, yaw, pitch, head, pos, rot, onGround)
		return
	}
	if fits {
		props := int32(0) // bit 0 on ground, bits 1+ the step count (0: a linear delta)
		if onGround {
			props = 1
		}
		if ticks > 0 {
			props |= 1 << 1
		}
		switch {
		case moved && turned:
			w := s.packet()
			w.VarInt(id)
			w.VarInt(props)
			if ticks > 0 {
				play.SteppedDeltaFlag(w, s.ver, false) // 26.4: queue behind the running steps, as 26.3 does
				w.VarInt(int32(ticks))                 // VecDelta.Stepped: the step's ticks, then its delta
			}
			w.Int16(int16(d[0]))
			w.Int16(int16(d[1]))
			w.Int16(int16(d[2]))
			w.Byte(yaw)
			w.Byte(pitch)
			s.queue(v778.ClientboundPlayMoveEntityPosRot, w)
		case moved:
			w := s.packet()
			w.VarInt(id)
			w.VarInt(props)
			if ticks > 0 {
				play.SteppedDeltaFlag(w, s.ver, false) // 26.4: queue behind the running steps, as 26.3 does
				w.VarInt(int32(ticks))                 // VecDelta.Stepped: the step's ticks, then its delta
			}
			w.Int16(int16(d[0]))
			w.Int16(int16(d[1]))
			w.Int16(int16(d[2]))
			s.queue(v778.ClientboundPlayMoveEntityPos, w)
		case turned:
			w := s.packet()
			w.VarInt(id)
			w.Bool(onGround)
			w.Byte(yaw)
			w.Byte(pitch)
			s.queue(v778.ClientboundPlayMoveEntityRot, w)
		}
		if headTurned {
			w := s.packet()
			w.VarInt(id)
			w.Byte(head)
			s.queue(v778.ClientboundPlayRotateHead, w)
		}
		return
	}
	w := s.packet()
	play.EntityPositionSync(w, s.ver, id, pos[0], pos[1], pos[2], float32(rot.Yaw()), float32(rot.Pitch()), float32(head)*360/256, onGround)
	s.queue(v778.ClientboundPlayEntityPositionSync, w)
	if play.SyncHasHeadYaw(s.ver) {
		return // 26.4 sends the head yaw in the sync
	}
	w = s.packet()
	w.VarInt(id)
	w.Byte(head)
	s.queue(v778.ClientboundPlayRotateHead, w)
}

// positionSync262 writes positionSync's packets in the 26.2 layouts: delta moves are three shorts
// with onGround as a trailing bool (move_entity_rot: yaw, pitch, onGround), and
// entity_position_sync is position, delta movement (unused by the client), yaw, pitch, onGround.
// The delta codec is the same as 26.3's.
func (s *Session) positionSync262(id int32, fits, moved, turned, headTurned bool, d [3]int64, yaw, pitch, head byte, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	if fits {
		switch {
		case moved && turned:
			w := s.packet()
			w.VarInt(id)
			w.Int16(int16(d[0]))
			w.Int16(int16(d[1]))
			w.Int16(int16(d[2]))
			w.Byte(yaw)
			w.Byte(pitch)
			w.Bool(onGround)
			s.queue(v778.ClientboundPlayMoveEntityPosRot, w)
		case moved:
			w := s.packet()
			w.VarInt(id)
			w.Int16(int16(d[0]))
			w.Int16(int16(d[1]))
			w.Int16(int16(d[2]))
			w.Bool(onGround)
			s.queue(v778.ClientboundPlayMoveEntityPos, w)
		case turned:
			w := s.packet()
			w.VarInt(id)
			w.Byte(yaw)
			w.Byte(pitch)
			w.Bool(onGround)
			s.queue(v778.ClientboundPlayMoveEntityRot, w)
		}
		if headTurned {
			w := s.packet()
			w.VarInt(id)
			w.Byte(head)
			s.queue(v778.ClientboundPlayRotateHead, w)
		}
		return
	}
	w := s.packet()
	w.VarInt(id)
	w.Float64(pos[0])
	w.Float64(pos[1])
	w.Float64(pos[2])
	w.Float64(0) // delta movement
	w.Float64(0)
	w.Float64(0)
	w.Float32(float32(rot.Yaw()))
	w.Float32(float32(rot.Pitch()))
	w.Bool(onGround)
	s.queue(v778.ClientboundPlayEntityPositionSync, w)
	w = s.packet()
	w.VarInt(id)
	w.Byte(head)
	s.queue(v778.ClientboundPlayRotateHead, w)
}

// setTrack records what an add_entity told the client: the delta base starts at the spawn position.
func (s *Session) setTrack(id int32, pos mgl64.Vec3, rot cube.Rotation) {
	s.setTrackHead(id, pos, rot, rot.Yaw())
}

// setTrackHead is setTrack for an entity spawned with its head yaw apart from its body's.
func (s *Session) setTrackHead(id int32, pos mgl64.Vec3, rot cube.Rotation, headYaw float64) {
	s.entMu.Lock()
	s.tracks[id] = &track{base: pos, yaw: angleByte(rot.Yaw()), pitch: angleByte(rot.Pitch()), hd: angleByte(headYaw), synced: true}
	s.entMu.Unlock()
}

// angleByte is an angle in degrees as the 1/256-turn byte Java uses.
func angleByte(deg float64) byte { return byte(int32(math.Floor(deg * 256 / 360))) }

// ViewEntityVelocity sets an entity's motion; for the player itself this is knockback.
func (s *Session) ViewEntityVelocity(e world.Entity, vel mgl64.Vec3) {
	id, ok := s.entityID(e)
	if !ok || s.drivenBySelf(e) {
		return
	}
	w := s.packet()
	w.VarInt(id)
	w.LpVec3(vel[0], vel[1], vel[2])
	s.queue(v778.ClientboundPlaySetEntityMotion, w)
}

// ViewEntityAction plays an entity animation.
func (s *Session) ViewEntityAction(e world.Entity, a world.EntityAction) {
	id, ok := s.entityID(e)
	if !ok {
		return
	}
	switch a := a.(type) {
	case entity.DeathAction:
		s.playerDeathSound(e) // attack_sound.go
		if id == selfEntityID {
			return // the client has its own death screen
		}
		// Health 0 makes the client play the death animation (falling over, turning red); the
		// DEATH entity event plays the death sound. The entity is spawned anew on respawn.
		w := s.packet()
		w.VarInt(id)
		w.Byte(dataLivingHealth)
		w.VarInt(dataTypeFloat)
		w.Float32(0)
		w.Byte(0xff)
		s.queue(v778.ClientboundPlaySetEntityData, w)
		w = s.packet()
		w.Int32(id)
		w.Byte(3) // EntityEvent.DEATH
		s.queue(v778.ClientboundPlayEntityEvent, w)
	case entity.SwingArmAction:
		if id == selfEntityID {
			s.selfSwingCount().Add(1)
			return // the client already swung
		}
		if s.is262() {
			// 26.2 has no swing_animation: animate action 0 swings the main hand (the client casts
			// the entity to LivingEntity; SwingArmAction is only sent for living entities).
			w := s.packet()
			w.VarInt(id)
			w.Byte(animate262SwingMainHand)
			s.queue(v778.ClientboundPlayAnimate, w)
			return
		}
		// 26.3 swings with swing_animation (animate no longer has a swing action).
		w := s.packet()
		w.VarInt(id)
		w.VarInt(0) // main hand
		w.VarInt(1) // SwingAnimationType.WHACK
		w.VarInt(6) // duration in ticks (SwingAnimation.DEFAULT)
		s.queue(v778.ClientboundPlaySwingAnimation, w)
	case entity.HurtAction:
		// damage_event makes the client play the hurt animation, and the hurt sound of its own player
		// only: other players' hurt sounds are sent as sounds (playerHurtSound).
		dt := damageGeneric
		if l := s.legacy(); l != nil {
			dt = version.Map(l.damageType, dt)
		}
		w := s.packet()
		w.VarInt(id)
		w.VarInt(dt)
		w.VarInt(0) // no cause entity
		w.VarInt(0) // no direct entity
		w.Bool(false)
		s.queue(v778.ClientboundPlayDamageEvent, w)
		if soundLog {
			s.log.Info("java damage_event", "entity", id, "self", id == selfEntityID)
		}
		if id != selfEntityID {
			s.viewMobData(e, id)           // its health (an iron golem's cracks, a wolf's tail)
			s.playerHurtSound(e, a.Source) // attack_sound.go
		}
	case interface{ TNTMinecartPrimed() }: // entity.MinecartPrimeAction (Crossfly Full)
		w := s.packet()
		w.Int32(id)
		w.Byte(70) // EntityEvent: a TNT minecart is primed
		s.queue(v778.ClientboundPlayEntityEvent, w)
	case entity.FireworkExplosionAction:
		s.viewFireworkExplosion(e, id) // firework.go
	case entity.StackSizeAction:
		s.viewEntityMeta(e, id) // an item entity's item (DATA_ITEM), with its new count
	case entity.CriticalHitAction:
		s.animate(id, 1) // CRITICAL_HIT
	case entity.EnchantedHitAction:
		s.animate(id, 2) // MAGIC_CRITICAL_HIT
	case mobActorEvent:
		if s.bossEntityEvent(e, id, a.ActorEvent()) { // mobdata_boss.go
			return
		}
		if id != selfEntityID {
			s.viewActorEvent(e, id, a.ActorEvent()) // a sheep eating grass, a wolf shaking...
		}
	}
}

// animate sends an animate packet (26.3 actions: 0 wake up, 1 critical hit, 2 magic critical hit).
// 26.2 numbers them by id instead: 0 swing main hand, 2 wake up, 3 swing off hand, 4 critical
// hit, 5 magic critical hit.
func (s *Session) animate(id int32, action byte) {
	if s.is262() {
		if int(action) >= len(animate262) {
			return
		}
		action = animate262[action]
	}
	w := s.packet()
	w.VarInt(id)
	w.Byte(action)
	s.queue(v778.ClientboundPlayAnimate, w)
}

// animate262 maps the 26.3 animate actions (ordinals) to the 26.2 action ids.
var animate262 = [...]byte{0: 2, 1: 4, 2: 5}

const animate262SwingMainHand = 0

// ViewBlockUpdate sends a changed block.
func (s *Session) ViewBlockUpdate(pos cube.Pos, b world.Block, layer int) {
	if layer == 0 {
		if previews := s.blockPreviews.Load(); previews != nil {
			if preview := (*previews)[pos]; preview != nil {
				b = preview
			}
		}
	}
	if layer != 0 {
		return // water layer changes: waterlogging fixer to come
	}
	b, _ = javaShown(b)
	s.updateFrame(pos, b)
	rid := world.BlockRuntimeID(b)
	bi := s.blk
	if int(rid) >= len(bi.java) {
		return
	}
	w := s.packet()
	w.Position(pos[0], pos[1], pos[2])

	state := int32(bi.java[rid])
	if jb, ok := b.(JavaBlock); ok {
		state = s.ver.BlockState(jb.JavaState())
	}
	if snowy := bi.snowy[rid]; snowy != 0 {
		if above, ok := s.ridAt(pos.Side(cube.FaceUp)); ok && bi.snowCover[above] {
			state = int32(snowy)
		}
	}
	w.VarInt(state)
	s.queue(v778.ClientboundPlayBlockUpdate, w)
	if jb, ok := b.(JavaBlock); ok {
		s.sendBlockEntity(pos, jb)
	} else if typ, data := blockEntityExtra(b); data != nil {
		s.sendBlockEntityData(pos, typ, data)
	}
	s.updateSnowyBelow(pos, bi.snowCover[rid])
}

// updateSnowyBelow resends the grass block, mycelium or podzol below pos, snowy if the block now at pos is snow.
// Java clients do not update the snowy property of blocks themselves, and Bedrock has no such state, so the block
// below gets no update of its own when snow is placed on it or removed.
func (s *Session) updateSnowyBelow(pos cube.Pos, snow bool) {
	below := pos.Side(cube.FaceDown)
	rid, ok := s.ridAt(below)
	if !ok {
		return
	}
	bi := s.blk
	if bi.snowy[rid] == 0 {
		return
	}
	state := bi.java[rid]
	if snow {
		state = bi.snowy[rid]
	}
	w := s.packet()
	w.Position(below[0], below[1], below[2])
	w.VarInt(int32(state))
	s.queue(v778.ClientboundPlayBlockUpdate, w)
}
