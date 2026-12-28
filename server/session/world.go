package session

import (
	"bytes"
	"fmt"
	"image/color"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/entity/effect"
	"github.com/df-mc/dragonfly/server/internal/nbtconv"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/particle"
	"github.com/df-mc/dragonfly/server/world/sound"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// NetworkEncodeableEntity is a world.EntityType where the save ID and network
// ID are not the same.
type NetworkEncodeableEntity interface {
	// NetworkEncodeEntity returns the network type ID of the entity. This is
	// NOT the save ID.
	NetworkEncodeEntity() string
}

// OffsetEntity is a world.EntityType that has an additional offset when sent
// over network. This is mostly the case for older entities such as players and
// TNT.
type OffsetEntity interface {
	NetworkOffset() float64
}

// entityHidden checks if a world.Entity is being explicitly hidden from the Session.
func (s *Session) entityHidden(e world.Entity) bool {
	s.entityMutex.RLock()
	_, ok := s.hiddenEntities[e.H().UUID()]
	s.entityMutex.RUnlock()
	return ok
}

// ViewEntity ...
func (s *Session) ViewEntity(e world.Entity) {
	if e.H() == s.ent {
		s.ViewEntityState(e)
		return
	}
	if s.entityHidden(e) {
		return
	}
	// Restore riding links after the entity is added.
	defer s.viewEntityLinks(e)
	runtimeID := world_handleRuntimeID(e.H())

	s.entityMutex.Lock()
	s.entityRuntimeIDs[e.H()] = runtimeID
	s.entities[runtimeID] = e.H()
	s.entityMutex.Unlock()

	if t, ok := textEntity(e); ok {
		s.viewText(t, runtimeID, t.Position())
		return
	}

	yaw, pitch := e.Rotation().Elem()
	metadata := s.entityMetadata(e)

	id := e.H().Type().EncodeEntity()
	switch v := e.(type) {
	case Controllable:
		_, actualPlayer := s.list().lookup(v.UUID())
		if !actualPlayer {
			actualPlayer = s.list().isPeer(v.UUID())
		}
		if !actualPlayer {
			var playFabID string
			if p, ok := v.(interface{ PlayFabID() string }); ok {
				playFabID = p.PlayFabID()
			}
			s.writePacket(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{
				ActionType:     protocol.PlayerListActionAdd,
				UUID:           v.UUID(),
				EntityUniqueID: int64(runtimeID),
				Username:       v.Name(),
				PlayFabID:      playFabID,
				BuildPlatform:  int32(protocol.DeviceUnknown),
				Skin:           skinToProtocol(v.Skin()),
			}}})
		}

		s.writePacket(&packet.AddPlayer{
			EntityMetadata:  metadata,
			EntityRuntimeID: runtimeID,
			GameType:        gameTypeFromMode(v.GameMode()),
			HeadYaw:         float32(yaw),
			Pitch:           float32(pitch),
			Position:        vec64To32(e.Position()),
			UUID:            v.UUID(),
			Username:        v.Name(),
			Yaw:             float32(yaw),
			BuildPlatform:   int32(protocol.DeviceUnknown),
			AbilityData: protocol.AbilityData{
				EntityUniqueID:     int64(runtimeID),
				PlayerPermissions:  playerPermissions(v),
				CommandPermissions: commandPermissions(v),
				Layers: []protocol.AbilityLayer{{
					Type:      protocol.AbilityLayerTypeBase,
					Abilities: protocol.AbilityCount - 1,
				}},
			},
		})
		if !actualPlayer {
			s.writePacket(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{
				ActionType: protocol.PlayerListActionRemove,
				UUID:       v.UUID(),
			}}})
		}
		// Every player entity gets its skin here, once: a real player only here, and a server-made
		// one (an NPC) again after the list entry that carried it is gone, or clients may show it
		// late or not at all.
		s.ViewSkin(e)
		return
	case *entity.Ent:
		switch e.H().Type() {
		case entity.ItemType:
			s.writePacket(&packet.AddItemActor{
				EntityUniqueID:  int64(runtimeID),
				EntityRuntimeID: runtimeID,
				Item:            instanceFromItem(s.br, v.Behaviour().(*entity.ItemBehaviour).Item()),
				Position:        vec64To32(v.Position().Add(entityOffset(e))),
				Velocity:        vec64To32(v.Velocity()),
				EntityMetadata:  metadata,
			})
			return
		case entity.FallingBlockType:
			metadata[protocol.EntityDataKeyVariant] = int32(s.br.BlockRuntimeID(v.Behaviour().(*entity.FallingBlockBehaviour).Block()))
		}
	}
	if v, ok := e.H().Type().(NetworkEncodeableEntity); ok {
		id = v.NetworkEncodeEntity()
	}

	var vel mgl64.Vec3
	if v, ok := e.(interface{ Velocity() mgl64.Vec3 }); ok {
		vel = v.Velocity()
	}

	s.writePacket(&packet.AddActor{
		EntityUniqueID:   int64(runtimeID),
		EntityRuntimeID:  runtimeID,
		EntityType:       id,
		EntityMetadata:   metadata,
		EntityProperties: entityProperties(e),
		Attributes:       entityAttributes(e),
		Position:         vec64To32(e.Position().Add(entityOffset(e))),
		Velocity:         vec64To32(vel),
		Pitch:            float32(pitch),
		Yaw:              float32(yaw),
		HeadYaw:          float32(entityHeadYaw(e, yaw)),
		BodyYaw:          float32(entityBodyYaw(e, yaw)),
	})
}

// ViewEntityGameMode ...
func (s *Session) ViewEntityGameMode(e world.Entity) {
	if s.entityHidden(e) {
		return
	}
	if s.entityRuntimeID(e) == selfEntityRuntimeID {
		// The player's own game mode went out with SendGameMode, followed by its abilities. An
		// UpdatePlayerGameType for itself after them makes the client reset its abilities to the
		// game type's defaults, which drops a custom mode's MayFly (survival flight).
		return
	}
	c, ok := e.(Controllable)
	if !ok {
		return
	}
	s.writePacket(&packet.UpdatePlayerGameType{
		GameType:       gameTypeFromMode(c.GameMode()),
		PlayerUniqueID: int64(s.entityRuntimeID(c)),
	})
}

// HideEntity ...
func (s *Session) HideEntity(e world.Entity) {
	if s.entityRuntimeID(e) == selfEntityRuntimeID {
		return
	}
	if rideable, ok := entity.RideableOf(e); ok {
		for _, rider := range rideable.Riders() {
			if rider.Handle != nil {
				s.viewEntityDismountHandles(rider.Handle, e.H(), true)
			}
		}
	}
	if rider, ok := entity.RiderOf(e); ok {
		if rideable := rider.RidingEntityHandle(); rideable != nil {
			s.viewEntityDismountHandles(e.H(), rideable, true)
		}
	}

	s.entityMutex.Lock()
	id := s.entityRuntimeIDs[e.H()]
	_, shown := s.entities[id]
	delete(s.entities, id)
	if _, controllable := e.(Controllable); !controllable {
		// Players stay known to the client, because they may still be in its player list.
		delete(s.entityRuntimeIDs, e.H())
	}
	delete(s.leashHolders, id)
	s.entityMutex.Unlock()
	if !shown {
		// The entity was not shown or was already removed some other way. We don't need to send a packet.
		return
	}
	if _, ok := textEntity(e); ok {
		s.hideText(id)
		return
	}
	s.dropMove(id, true)
	s.writePacket(&packet.RemoveActor{EntityUniqueID: int64(id)})
}

// ViewEntityMovement ...
func (s *Session) ViewEntityMovement(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	s.chunksMoved(e, pos)
	id := s.entityRuntimeID(e)
	if (id == selfEntityRuntimeID && s.moving) || s.entityHidden(e) || s.drivenBySelf(e) {
		return
	}
	if t, ok := textEntity(e); ok {
		s.viewText(t, id, pos)
		return
	}
	s.viewEntityAbsoluteMovement(id, e, pos, rot, onGround, false)
}

// ViewEntityDisplacement ...
func (s *Session) ViewEntityDisplacement(e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround bool) {
	s.chunksMoved(e, pos)
	if s.entityHidden(e) {
		return
	}
	id := s.entityRuntimeID(e)
	if t, ok := textEntity(e); ok {
		s.viewText(t, id, pos)
		return
	}
	s.viewEntityAbsoluteMovement(id, e, pos, rot, onGround, true)
}

func (s *Session) viewEntityAbsoluteMovement(id uint64, e world.Entity, pos mgl64.Vec3, rot cube.Rotation, onGround, authoritative bool) {
	flags := byte(0)
	if onGround {
		flags |= packet.MoveFlagOnGround
	}
	if authoritative {
		flags |= packet.MoveFlagTeleport
	}
	// The rotation is pitch, yaw and head yaw, read by BDS into
	// MoveActorAbsoluteData. The body yaw is not sent: clients turn the body.
	pk := &packet.MoveActorAbsolute{
		EntityRuntimeID: id,
		Position:        vec64To32(pos.Add(entityOffset(e))),
		Rotation:        vec64To32(mgl64.Vec3{rot.Pitch(), rot.Yaw(), entityHeadYaw(e, rot.Yaw())}),
		Flags:           flags,
	}
	if authoritative || id == selfEntityRuntimeID {
		// Server-made moves and teleports go at once: they are corrections the client must not miss.
		s.dropMove(id, false)
		s.writeMove(pk)
		return
	}
	if r, ok := entity.RideableOf(e); ok && r.ControllingRider() == s.ent && s.ent != nil {
		// What this client steers itself goes at once: kept for the next tick, it would answer the keys late.
		s.dropMove(id, false)
		s.writeMove(pk)
		return
	}
	s.queueMove(pk)
}

// writeMove writes the move of an entity shown to the client. If the connection takes encoded packets, the move is
// encoded only once for all viewers.
func (s *Session) writeMove(pk *packet.MoveActorAbsolute) {
	if s.rawConn != nil && pk.EntityRuntimeID > selfEntityRuntimeID {
		s.entityMutex.RLock()
		e := s.entities[pk.EntityRuntimeID]
		s.entityMutex.RUnlock()
		if e != nil {
			s.writePacket(encodeMovement(e, *pk))
			return
		}
	}
	// The connection may convert the packet, or the runtime ID is specific to this session, so it can't be shared.
	s.writePacket(pk)
}

// encodedMovement is a movement packet encoded using the latest protocol. It is shared between sessions and must not be
// modified.
type encodedMovement struct {
	packet.MoveActorAbsolute
	buf [32]byte
	raw []byte
}

// encodeMovement encodes a movement of the entity. The last encoded movement of the entity is returned if it is equal,
// so that a movement is encoded only once for all viewers.
func encodeMovement(e *world.EntityHandle, pk packet.MoveActorAbsolute) *encodedMovement {
	last := world_handleMovement(e)
	if m, ok := last.Load().(*encodedMovement); ok && sameMovement(m.MoveActorAbsolute, pk) {
		return m
	}
	m := &encodedMovement{MoveActorAbsolute: pk}
	b := bytes.NewBuffer(m.buf[:0])
	_ = (&packet.Header{PacketID: m.ID()}).Write(b)
	m.Marshal(minecraft.DefaultProtocol.NewWriter(b, 0))
	m.raw = b.Bytes()[:b.Len():b.Len()]
	last.Store(m)
	return m
}

// sameMovement reports whether a and b encode to identical wire bytes, comparing float32 fields by bit pattern so +0
// and -0 are distinguished.
func sameMovement(a, b packet.MoveActorAbsolute) bool {
	return a.EntityRuntimeID == b.EntityRuntimeID && a.Flags == b.Flags &&
		math.Float32bits(a.Position[0]) == math.Float32bits(b.Position[0]) &&
		math.Float32bits(a.Position[1]) == math.Float32bits(b.Position[1]) &&
		math.Float32bits(a.Position[2]) == math.Float32bits(b.Position[2]) &&
		math.Float32bits(a.Rotation[0]) == math.Float32bits(b.Rotation[0]) &&
		math.Float32bits(a.Rotation[1]) == math.Float32bits(b.Rotation[1]) &&
		math.Float32bits(a.Rotation[2]) == math.Float32bits(b.Rotation[2])
}

// ViewEntityVelocity ...
func (s *Session) ViewEntityVelocity(e world.Entity, velocity mgl64.Vec3) {
	if s.entityHidden(e) || s.drivenBySelf(e) {
		return
	}
	if _, ok := textEntity(e); ok {
		return
	}
	s.writePacket(&packet.SetActorMotion{
		EntityRuntimeID: s.entityRuntimeID(e),
		Velocity:        vec64To32(velocity),
	})
}

// entityOffset returns the offset that entities have client-side.
func entityOffset(e world.Entity) mgl64.Vec3 {
	if offset, ok := e.H().Type().(OffsetEntity); ok {
		return mgl64.Vec3{0, offset.NetworkOffset()}
	}
	return mgl64.Vec3{}
}

// ViewTime ...
func (s *Session) ViewTime(time int) {
	s.writePacket(&packet.SetTime{Time: int32(time)})
}

// ViewTimeCycle ...
func (s *Session) ViewTimeCycle(doDayLightCycle bool) {
	s.sendGameRules([]protocol.GameRule{{Name: "dodaylightcycle", Value: doDayLightCycle}})
}

// ViewEntityTeleport ...
func (s *Session) ViewEntityTeleport(e world.Entity, position mgl64.Vec3) {
	s.chunksMoved(e, position)
	id := s.entityRuntimeID(e)
	if s.entityHidden(e) {
		return
	}

	if t, ok := textEntity(e); ok {
		s.viewText(t, id, position)
		return
	}

	yaw, pitch := e.Rotation().Elem()
	if id == selfEntityRuntimeID {
		s.teleportPos.Store(&position)
	} else {
		s.dropMove(id, false)
	}

	s.writePacket(&packet.SetActorMotion{EntityRuntimeID: id})
	if _, ok := e.(Controllable); ok {
		s.writePacket(&packet.MovePlayer{
			EntityRuntimeID: id,
			Position:        vec64To32(position.Add(entityOffset(e))),
			Pitch:           float32(pitch),
			Yaw:             float32(yaw),
			HeadYaw:         float32(yaw),
			Mode:            packet.MoveModeTeleport,
			TeleportData: protocol.Option(protocol.TeleportData{
				TeleportCause: packet.TeleportCauseUnknown,
			}),
		})
		return
	}
	s.viewEntityAbsoluteMovement(id, e, position, e.Rotation(), false, true)
}

// ViewEntityMount shows an entity riding another entity.
func (s *Session) ViewEntityMount(rider world.Entity, rideable world.Entity, driver bool) {
	s.viewEntityMountHandles(rider.H(), rideable.H(), driver)
}

// ViewEntityDismount shows an entity getting off another entity.
func (s *Session) ViewEntityDismount(rider world.Entity, rideable world.Entity) {
	s.viewEntityDismount(rider, rideable, false)
}

func (s *Session) viewEntityMountHandles(rider, rideable *world.EntityHandle, driver bool) {
	riderID, rideableID := s.handleRuntimeID(rider), s.handleRuntimeID(rideable)
	if riderID == 0 || rideableID == 0 || riderID == rideableID {
		return
	}
	linkType := protocol.EntityLinkPassenger
	if driver {
		linkType = protocol.EntityLinkRider
	}
	s.writePacket(&packet.SetActorLink{EntityLink: protocol.EntityLink{
		RiddenEntityUniqueID: int64(rideableID),
		RiderEntityUniqueID:  int64(riderID),
		Type:                 byte(linkType),
		RiderInitiated:       true,
	}})
}

func (s *Session) viewEntityDismount(rider, rideable world.Entity, immediate bool) {
	s.viewEntityDismountHandles(rider.H(), rideable.H(), immediate)
}

func (s *Session) viewEntityDismountHandles(rider, rideable *world.EntityHandle, immediate bool) {
	riderID, rideableID := s.handleRuntimeID(rider), s.handleRuntimeID(rideable)
	if riderID == 0 || rideableID == 0 || riderID == rideableID {
		return
	}
	s.writePacket(&packet.SetActorLink{EntityLink: protocol.EntityLink{
		RiddenEntityUniqueID: int64(rideableID),
		RiderEntityUniqueID:  int64(riderID),
		Type:                 byte(protocol.EntityLinkRemove),
		Immediate:            immediate,
		RiderInitiated:       true,
	}})
}

func (s *Session) viewEntityLinks(e world.Entity) {
	s.viewLeashHolder(e) // mob_leash.go
	if rideable, ok := entity.RideableOf(e); ok {
		controller := rideable.ControllingRider()
		for _, rider := range rideable.Riders() {
			if rider.Handle != nil {
				s.viewEntityMountHandles(rider.Handle, e.H(), controller == rider.Handle)
			}
		}
	}
	if rider, ok := entity.RiderOf(e); ok {
		if rideable := rider.RidingEntityHandle(); rideable != nil {
			s.viewEntityMountHandles(e.H(), rideable, rider.RidingEntityController())
		}
	}
}

// ViewEntityItems ...
func (s *Session) ViewEntityItems(e world.Entity) {
	runtimeID := s.entityRuntimeID(e)
	if runtimeID == selfEntityRuntimeID || s.entityHidden(e) {
		// Don't view the items of the entity if the entity is the Controllable entity of the session.
		return
	}
	c, ok := e.(item.Carrier)
	if !ok {
		return
	}

	mainHand, offHand := c.HeldItems()
	_, isPlayer := e.(Controllable)
	if h, ok := e.(interface {
		Invisible() bool
		NameTag() string
	}); ok && isPlayer && h.Invisible() && h.NameTag() == "" {
		// A hidden player (invisible with no name shown, as a tank driver in the tank arena)
		// holds nothing for others: held items show even on invisible players. Invisible mobs
		// keep showing their items, as on BDS.
		mainHand, offHand = item.Stack{}, item.Stack{}
	}

	// Show the main hand item.
	s.writePacket(&packet.MobEquipment{
		EntityRuntimeID: runtimeID,
		NewItem:         instanceFromItem(s.br, mainHand),
	})
	// Show the off-hand item.
	s.writePacket(&packet.MobEquipment{
		EntityRuntimeID: runtimeID,
		NewItem:         instanceFromItem(s.br, offHand),
		WindowID:        protocol.WindowIDOffHand,
	})
}

// HideHelmet, if set, reports helmets other Bedrock players are not shown: a head drawn some other
// way (on the wearer's skin) would be covered by the item.
var HideHelmet func(item.Stack) bool

// ViewEntityArmour ...
func (s *Session) ViewEntityArmour(e world.Entity) {
	runtimeID := s.entityRuntimeID(e)
	if runtimeID == selfEntityRuntimeID || s.entityHidden(e) {
		// Don't view the items of the entity if the entity is the Controllable entity of the session.
		return
	}
	var helmet, chestplate, leggings, boots, body item.Stack
	armoured, hasArmour := e.(interface {
		Armour() *inventory.Armour
	})
	if hasArmour {
		if inv := armoured.Armour(); inv != nil {
			helmet, chestplate, leggings, boots = inv.Helmet(), inv.Chestplate(), inv.Leggings(), inv.Boots()
		} else {
			hasArmour = false
		}
	}
	// Body armour, such as horse armour, goes in the body slot.
	b, hasBody := lookupEntity[BodyArmouredEntity](e)
	if hasBody {
		body = b.BodyArmour()
	}
	if !hasArmour && !hasBody {
		return
	}
	if f := HideHelmet; f != nil && f(helmet) {
		helmet = item.Stack{}
	}

	// Show the entity's armour
	s.writePacket(&packet.MobArmourEquipment{
		EntityRuntimeID: runtimeID,
		Helmet:          instanceFromItem(s.br, helmet),
		Chestplate:      instanceFromItem(s.br, chestplate),
		Leggings:        instanceFromItem(s.br, leggings),
		Boots:           instanceFromItem(s.br, boots),
		Body:            instanceFromItem(s.br, body),
	})
}

// ViewItemCooldown ...
func (s *Session) ViewItemCooldown(item world.Item, duration time.Duration) {
	name, _ := item.EncodeItem()
	category := strings.Split(name, ":")[1]
	if c, ok := item.(interface{ CooldownCategory() string }); ok {
		category = c.CooldownCategory()
	}
	s.writePacket(&packet.ClientStartItemCooldown{
		Category: category,
		Duration: int32(duration.Milliseconds() / 50),
	})
}

// ViewSleepingPlayers ...
func (s *Session) ViewSleepingPlayers(sleeping, total int) {
	buf := bytes.NewBuffer(nil)
	_ = nbt.NewEncoderWithEncoding(buf, nbt.NetworkLittleEndian).Encode(map[string]any{
		"ableToSleep":          int32(1),
		"overworldPlayerCount": int32(max(total, 1)),
		"sleepingPlayerCount":  int32(sleeping),
	})

	eventData := buf.Bytes()

	s.writePacket(&packet.LevelEventGeneric{
		EventID:             packet.LevelEventSleepingPlayers,
		SerialisedEventData: eventData[2 : len(eventData)-1],
	})
}

// ViewParticle ...
func (s *Session) ViewParticle(pos mgl64.Vec3, p world.Particle) {
	switch pa := p.(type) {
	case particle.DragonEggTeleport:
		xSign, ySign, zSign := 0, 0, 0
		if pa.Diff.X() < 0 {
			xSign = 1 << 24
		}
		if pa.Diff.Y() < 0 {
			ySign = 1 << 25
		}
		if pa.Diff.Z() < 0 {
			zSign = 1 << 26
		}

		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesDragonEgg,
			Position:  vec64To32(pos),
			EventData: int32((((((abs(pa.Diff.X()) << 16) | (abs(pa.Diff.Y()) << 8)) | abs(pa.Diff.Z())) | xSign) | ySign) | zSign),
		})
	case particle.Note:
		s.writePacket(&packet.BlockEvent{
			EventType: pa.Instrument.Int32(),
			EventData: int32(pa.Pitch),
			Position:  protocol.BlockPos{int32(pos.X()), int32(pos.Y()), int32(pos.Z())},
		})
	case particle.HugeExplosion:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesExplosion,
			Position:  vec64To32(pos),
		})
	case particle.WindExplosion:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesWindExplosion,
			Position:  vec64To32(pos),
		})
	case particle.BoneMeal:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleCropGrowth,
			Position:  vec64To32(pos),
			EventData: int32(boolByte(pa.Area)),
		})
	case particle.BlockForceField:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleDenyBlock,
			Position:  vec64To32(pos),
		})
	case particle.BlockBreak:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesDestroyBlock,
			Position:  vec64To32(pos),
			EventData: int32(s.br.BlockRuntimeID(pa.Block)),
		})
	case particle.BlockBreakNoSound:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesDestroyBlockNoSound,
			Position:  vec64To32(pos),
			EventData: int32(s.br.BlockRuntimeID(pa.Block)),
		})
	case particle.PunchBlock:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesCrackBlockDown + int32(pa.Face),
			Position:  vec64To32(pos),
			EventData: int32(s.br.BlockRuntimeID(pa.Block)),
		})
	case particle.Legacy:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | pa.Bedrock,
			Position:  vec64To32(pos),
			EventData: pa.Data,
		})
	case particle.Heart:
		s.writePacket(&packet.SpawnParticleEffect{
			EntityUniqueID: -1,
			Position:       vec64To32(pos),
			ParticleName:   "minecraft:heart_particle",
		})
	case particle.Vibration:
		s.viewVibration(pos, pa)
	case particle.Shriek:
		s.viewShriek(pos)
	case particle.Named:
		if pa.Bedrock == "" {
			return
		}
		s.writePacket(&packet.SpawnParticleEffect{
			EntityUniqueID: -1,
			Position:       vec64To32(pos),
			ParticleName:   pa.Bedrock,
		})
	case particle.EndermanTeleport:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesTeleport,
			Position:  vec64To32(pos),
		})
	case particle.MobSpawnerSpawn:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesMobBlockSpawn,
			Position:  vec64To32(pos),
			EventData: int32(pa.Width + pa.Height<<8),
		})
	case particle.Flame:
		if pa.Colour != (color.RGBA{}) {
			s.writePacket(&packet.LevelEvent{
				EventType: packet.LevelEventParticleLegacyEvent | 57,
				Position:  vec64To32(pos),
				EventData: nbtconv.Int32FromRGBA(pa.Colour),
			})
			return
		}
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 8,
			Position:  vec64To32(pos),
		})
	case particle.Evaporate:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesEvaporateWater,
			Position:  vec64To32(pos),
		})
	case particle.SnowballPoof:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 15,
			Position:  vec64To32(pos),
		})
	case particle.EggSmash:
		rid, meta, _ := world.ItemRuntimeID(item.Egg{})
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 14,
			EventData: (rid << 16) | int32(meta),
			Position:  vec64To32(pos),
		})
	case particle.Splash:
		if (pa.Colour == color.RGBA{}) {
			pa.Colour, _ = effect.ResultingColour(nil)
		}
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticlesPotionSplash,
			EventData: (int32(pa.Colour.A) << 24) | (int32(pa.Colour.R) << 16) | (int32(pa.Colour.G) << 8) | int32(pa.Colour.B),
			Position:  vec64To32(pos),
		})
	case particle.Effect:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 34,
			EventData: (int32(pa.Colour.A) << 24) | (int32(pa.Colour.R) << 16) | (int32(pa.Colour.G) << 8) | int32(pa.Colour.B),
			Position:  vec64To32(pos),
		})
	case particle.EntityFlame:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 19,
			Position:  vec64To32(pos),
		})
	case particle.Dust:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 33,
			Position:  vec64To32(pos),
			EventData: nbtconv.Int32FromRGBA(pa.Colour),
		})
	case particle.WaterDrip:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 28,
			Position:  vec64To32(pos),
		})
	case particle.LavaDrip:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 29,
			Position:  vec64To32(pos),
		})
	case particle.Lava:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 10,
			Position:  vec64To32(pos),
		})
	case particle.DustPlume:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventParticleLegacyEvent | 88,
			Position:  vec64To32(pos),
		})
	}
}

// tierToSoundEvent converts an item.ArmourTier to a sound event associated with equipping it.
func tierToSoundEvent(tier item.ArmourTier) string {
	switch tier.(type) {
	case item.ArmourTierLeather:
		return packet.SoundEventEquipLeather
	case item.ArmourTierCopper:
		return packet.SoundEventEquipCopper
	case item.ArmourTierGold:
		return packet.SoundEventEquipGold
	case item.ArmourTierChain:
		return packet.SoundEventEquipChain
	case item.ArmourTierIron:
		return packet.SoundEventEquipIron
	case item.ArmourTierDiamond:
		return packet.SoundEventEquipDiamond
	case item.ArmourTierNetherite:
		return packet.SoundEventEquipNetherite
	}
	return packet.SoundEventEquipGeneric
}

// playSound plays a world.Sound at a position, disabling relative volume if set to true.
func (s *Session) playSound(pos mgl64.Vec3, t world.Sound, disableRelative bool) {
	pk := &packet.LevelSoundEvent{
		Position:              vec64To32(pos),
		EntityType:            ":",
		ExtraData:             -1,
		DisableRelativeVolume: disableRelative,
	}
	// Mob sound events (server/mob.Sound): the client picks the sound from
	// the event and the entity type, as for BDS.
	if ls, ok := t.(interface {
		LevelSoundEvent() (event, entityType string, baby bool)
	}); ok {
		if cs, ok := t.(interface{ BedrockClientSide() bool }); ok && cs.BedrockClientSide() {
			// The client plays it by itself (mob ambient sounds); only Java gets it.
			return
		}
		pk.SoundType, pk.EntityType, pk.BabyMob = ls.LevelSoundEvent()
		s.writePacket(pk)
		return
	}
	switch so := t.(type) {
	case sound.EquipItem:
		switch i := so.Item.(type) {
		case item.Helmet:
			pk.SoundType = tierToSoundEvent(i.Tier)
		case item.Chestplate:
			pk.SoundType = tierToSoundEvent(i.Tier)
		case item.Leggings:
			pk.SoundType = tierToSoundEvent(i.Tier)
		case item.Boots:
			pk.SoundType = tierToSoundEvent(i.Tier)
		case item.Elytra:
			pk.SoundType = packet.SoundEventEquipElytra
		default:
			pk.SoundType = packet.SoundEventEquipGeneric
		}
	case sound.Note:
		pk.SoundType = packet.SoundEventNote
		pk.ExtraData = (so.Instrument.Int32() << 8) | int32(so.Pitch)
	case sound.DoorCrash:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundZombieDoorCrash,
			Position:  vec64To32(pos),
		})
		return
	case sound.Explosion:
		pk.SoundType = packet.SoundEventExplode
	case sound.Thunder:
		pk.SoundType, pk.EntityType = packet.SoundEventThunder, "minecraft:lightning_bolt"
	case sound.PressurePlateClickOn:
		pk.SoundType, pk.ExtraData = packet.SoundEventPressurePlateClickOn, int32(s.br.BlockRuntimeID(so.Block))
	case sound.PressurePlateClickOff:
		pk.SoundType, pk.ExtraData = packet.SoundEventPressurePlateClickOff, int32(s.br.BlockRuntimeID(so.Block))
	case sound.ButtonClickOn:
		pk.SoundType, pk.ExtraData = packet.SoundEventButtonClickOn, int32(s.br.BlockRuntimeID(so.Block))
	case sound.ButtonClickOff:
		pk.SoundType, pk.ExtraData = packet.SoundEventButtonClickOff, int32(s.br.BlockRuntimeID(so.Block))
	case sound.Click:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundClick,
			Position:  vec64To32(pos),
		})
		return
	case sound.ClickFail:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundClickFail,
			Position:  vec64To32(pos),
		})
		return
	case sound.SignWaxed:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventWaxOn,
			Position:  vec64To32(pos),
		})
		return
	case sound.WaxedSignFailedInteraction:
		pk.SoundType = packet.SoundEventWaxedSignInteractFail
	case sound.WaxRemoved:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventWaxOff,
			Position:  vec64To32(pos),
		})
		return
	case sound.CopperScraped:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventScrape,
			Position:  vec64To32(pos),
		})
		return
	case sound.Pop:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundInfinityArrowPickup,
			Position:  vec64To32(pos),
		})
		return
	case sound.Teleport:
		pk.SoundType = packet.SoundEventTeleport
	case sound.ItemAdd:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundAddItem,
			Position:  vec64To32(pos),
		})
		return
	case sound.ItemFrameRemove:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundItemFrameRemoveItem,
			Position:  vec64To32(pos),
		})
		return
	case sound.ItemFrameRotate:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundItemFrameRotateItem,
			Position:  vec64To32(pos),
		})
		return
	case sound.GhastWarning:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundGhastWarning,
			Position:  vec64To32(pos),
		})
		return
	case sound.GhastShoot:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundGhastFireball,
			Position:  vec64To32(pos),
		})
		return
	case sound.TNT:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundFuse,
			Position:  vec64To32(pos),
		})
		return
	case sound.FireworkLaunch:
		pk.SoundType = packet.SoundEventLaunch
	case sound.FireworkHugeBlast:
		pk.SoundType = packet.SoundEventLargeBlast
	case sound.FireworkBlast:
		pk.SoundType = packet.SoundEventBlast
	case sound.FireworkTwinkle:
		pk.SoundType = packet.SoundEventTwinkle
	case sound.FurnaceCrackle:
		pk.SoundType = packet.SoundEventFurnaceUse
	case sound.CampfireCrackle:
		pk.SoundType = packet.SoundEventCampfireCrackle
	case sound.BlastFurnaceCrackle:
		pk.SoundType = packet.SoundEventBlastFurnaceUse
	case sound.SmokerCrackle:
		pk.SoundType = packet.SoundEventSmokerUse
	case sound.PotionBrewed:
		pk.SoundType = packet.SoundEventPotionBrewed
	case sound.UseSpyglass:
		pk.SoundType = packet.SoundEventUseSpyglass
	case sound.StopUsingSpyglass:
		pk.SoundType = packet.SoundEventStopUsingSpyglass
	case sound.GoatHorn:
		switch so.Horn {
		case sound.Ponder():
			pk.SoundType = packet.SoundEventGoatCall0
		case sound.Sing():
			pk.SoundType = packet.SoundEventGoatCall1
		case sound.Seek():
			pk.SoundType = packet.SoundEventGoatCall2
		case sound.Feel():
			pk.SoundType = packet.SoundEventGoatCall3
		case sound.Admire():
			pk.SoundType = packet.SoundEventGoatCall4
		case sound.Call():
			pk.SoundType = packet.SoundEventGoatCall5
		case sound.Yearn():
			pk.SoundType = packet.SoundEventGoatCall6
		case sound.Dream():
			pk.SoundType = packet.SoundEventGoatCall7
		}
	case sound.FireExtinguish:
		pk.SoundType = packet.SoundEventExtinguishFire
	case sound.Ignite:
		pk.SoundType = packet.SoundEventIgnite
	case sound.EnderEyePlaced:
		pk.SoundType = packet.SoundEventEnderEyePlaced
	case sound.EndPortalCreated:
		pk.SoundType = packet.SoundEventEndPortalCreated
	case sound.Burning:
		pk.SoundType = packet.SoundEventPlayerHurtOnFire
	case sound.Drowning:
		pk.SoundType = packet.SoundEventPlayerHurtDrown
	case sound.Fall:
		pk.EntityType = "minecraft:player"
		if so.Distance > 4 {
			pk.SoundType = packet.SoundEventFallBig
			break
		}
		pk.SoundType = packet.SoundEventFallSmall
	case sound.Burp:
		pk.SoundType = packet.SoundEventBurp
	case sound.Eat:
		// Played by name: Bedrock clients ignore the "eat" sound event without the item it is for.
		s.playNamedSound(pos, "random.eat", 0.5+0.5*rand.Float32(), 1+(rand.Float32()-rand.Float32())*0.2)
		return
	case sound.Drink:
		name := "random.drink"
		if so.Honey {
			name = "random.drink_honey"
		}
		s.playNamedSound(pos, name, 0.5, 0.9+0.1*rand.Float32())
		return
	case sound.CauldronEvent:
		events := map[sound.CauldronEventType]int32{
			sound.CauldronFillWater: packet.LevelEventCauldronFillWater, sound.CauldronTakeWater: packet.LevelEventCauldronTakeWater,
			sound.CauldronFillLava: packet.LevelEventCauldronFillLava, sound.CauldronTakeLava: packet.LevelEventCauldronTakeLava,
			sound.CauldronAddDye: packet.LevelEventCauldronAddDye, sound.CauldronDyeArmour: packet.LevelEventCauldronDyeArmor,
			sound.CauldronCleanArmour: packet.LevelEventCauldronCleanArmor, sound.CauldronExplode: packet.LevelEventCauldronExplode,
			sound.CauldronFillPowderSnow: packet.LevelEventCauldronFillPowderSnow, sound.CauldronTakePowderSnow: packet.LevelEventCauldronTakePowderSnow,
		}
		s.writePacket(&packet.LevelEvent{EventType: events[so.Event], Position: vec64To32(pos)})
		return
	case sound.BrittleIceCrack:
		rid := int32(s.br.BlockRuntimeID(so.Block))
		if so.Particles {
			s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventParticlesCrackBlock, Position: vec64To32(pos), EventData: rid})
		}
		pk.SoundType, pk.ExtraData = packet.SoundEventHit, rid
	case sound.ArmourStandPlace:
		s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventSoundArmorStandPlace, Position: vec64To32(pos)})
		return
	case sound.ArmourStandHit:
		s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventSoundArmorStandHit, Position: vec64To32(pos)})
		return
	case sound.ArmourStandLand:
		s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventSoundArmorStandLand, Position: vec64To32(pos)})
		return
	case sound.ArmourStandBreak:
		s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventParticlesDestroyArmorStand, Position: vec64To32(pos), EventData: 1})
		s.writePacket(&packet.LevelEvent{EventType: packet.LevelEventSoundArmorStandBreak, Position: vec64To32(pos)})
		return
	case sound.CushionPlace:
		pk.SoundType, pk.EntityType = packet.SoundEventSpawn, "minecraft:cushion"
	case sound.CushionSit:
		pk.SoundType, pk.EntityType = packet.SoundEventMount, "minecraft:cushion"
	case sound.CushionBreak:
		pk.SoundType, pk.EntityType = packet.SoundEventDeath, "minecraft:cushion"
	case sound.DoorOpen:
		pk.SoundType, pk.ExtraData = packet.SoundEventDoorOpen, int32(s.br.BlockRuntimeID(so.Block))
	case sound.DoorClose:
		pk.SoundType, pk.ExtraData = packet.SoundEventDoorClose, int32(s.br.BlockRuntimeID(so.Block))
	case sound.TrapdoorOpen:
		pk.SoundType, pk.ExtraData = packet.SoundEventTrapdoorOpen, int32(s.br.BlockRuntimeID(so.Block))
	case sound.TrapdoorClose:
		pk.SoundType, pk.ExtraData = packet.SoundEventTrapdoorClose, int32(s.br.BlockRuntimeID(so.Block))
	case sound.FenceGateOpen:
		pk.SoundType, pk.ExtraData = packet.SoundEventFenceGateOpen, int32(s.br.BlockRuntimeID(so.Block))
	case sound.FenceGateClose:
		pk.SoundType, pk.ExtraData = packet.SoundEventFenceGateClose, int32(s.br.BlockRuntimeID(so.Block))
	case sound.Deny:
		pk.SoundType = packet.SoundEventDeny
	case sound.BlockPlace:
		pk.SoundType, pk.ExtraData = packet.SoundEventPlace, int32(s.br.BlockRuntimeID(so.Block))
	case sound.AnvilLand:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundAnvilLand,
			Position:  vec64To32(pos),
		})
		return
	case sound.AnvilUse:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundAnvilUsed,
			Position:  vec64To32(pos),
		})
		return
	case sound.AnvilBreak:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundAnvilBroken,
			Position:  vec64To32(pos),
		})
		return
	case sound.ChestClose:
		pk.SoundType = packet.SoundEventChestClosed
	case sound.ChestOpen:
		pk.SoundType = packet.SoundEventChestOpen
	case sound.EnderChestClose:
		pk.SoundType = packet.SoundEventEnderChestClosed
	case sound.EnderChestOpen:
		pk.SoundType = packet.SoundEventEnderChestOpen
	case sound.BarrelClose:
		pk.SoundType = packet.SoundEventBarrelClose
	case sound.BarrelOpen:
		pk.SoundType = packet.SoundEventBarrelOpen
	case sound.BlockBreaking:
		pk.SoundType, pk.ExtraData = packet.SoundEventHit, int32(s.br.BlockRuntimeID(so.Block))
	case sound.ItemBreak:
		pk.SoundType = packet.SoundEventBreak
	case sound.ShieldBlock:
		pk.SoundType = packet.SoundEventShieldBlock
	case sound.Lunge:
		switch so.Level {
		case 1:
			pk.SoundType = packet.SoundEventItemEnchantLunge1
		case 2:
			pk.SoundType = packet.SoundEventItemEnchantLunge2
		default:
			pk.SoundType = packet.SoundEventItemEnchantLunge3
		}
	case sound.ItemUseOn:
		pk.SoundType, pk.ExtraData = packet.SoundEventItemUseOn, int32(s.br.BlockRuntimeID(so.Block))
	case sound.Fizz:
		pk.SoundType = packet.SoundEventFizz
	case sound.GlassBreak:
		pk.SoundType = packet.SoundEventGlass
	case sound.Attack:
		pk.SoundType, pk.EntityType = packet.SoundEventAttackStrong, "minecraft:player"
		if !so.Damage {
			pk.SoundType = packet.SoundEventAttackNoDamage
		}
	case sound.BucketFill:
		if _, water := so.Liquid.(block.Water); water {
			pk.SoundType = packet.SoundEventBucketFillWater
			break
		}
		pk.SoundType = packet.SoundEventBucketFillLava
	case sound.BucketFillPowderSnow:
		pk.SoundType = packet.SoundEventBucketFillPowderSnow
	case sound.BucketEmptyPowderSnow:
		pk.SoundType = packet.SoundEventBucketEmptyPowderSnow
	case sound.BucketEmpty:
		if _, water := so.Liquid.(block.Water); water {
			pk.SoundType = packet.SoundEventBucketEmptyWater
			break
		}
		pk.SoundType = packet.SoundEventBucketEmptyLava
	case sound.BowShoot:
		pk.SoundType = packet.SoundEventBow
	case sound.CrossbowLoad:
		switch so.Stage {
		case sound.CrossbowLoadingStart:
			pk.SoundType = packet.SoundEventCrossbowLoadingStart
			if so.QuickCharge {
				pk.SoundType = packet.SoundEventCrossbowQuickChargeStart
			}
		case sound.CrossbowLoadingMiddle:
			pk.SoundType = packet.SoundEventCrossbowLoadingMiddle
			if so.QuickCharge {
				pk.SoundType = packet.SoundEventCrossbowQuickChargeMiddle
			}
		case sound.CrossbowLoadingEnd:
			pk.SoundType = packet.SoundEventCrossbowLoadingEnd
			if so.QuickCharge {
				pk.SoundType = packet.SoundEventCrossbowQuickChargeEnd
			}
		default:
			panic("invalid crossbow loading stage")
		}
	case sound.CrossbowShoot:
		pk.SoundType = packet.SoundEventCrossbowShoot
	case sound.ArrowHit:
		pk.SoundType = packet.SoundEventBowHit
	case sound.ItemThrow:
		pk.SoundType, pk.EntityType = packet.SoundEventThrow, "minecraft:player"
	case sound.WindChargeThrow:
		pk.SoundType, pk.EntityType = packet.SoundEventThrow, "minecraft:player"
	case sound.WindChargeBurst:
		pk.SoundType = packet.SoundEventWindChargeBurst
	case sound.CandleExtinguish:
		pk.SoundType = packet.SoundEventExtinguishCandle
	case sound.FishingRodCast:
		pk.SoundType, pk.EntityType = packet.SoundEventThrow, "minecraft:player"
	case sound.FishingRodRetrieve:
		return
	case sound.LevelUp:
		pk.SoundType, pk.ExtraData = packet.SoundEventLevelUp, 0x10000000
	case sound.Experience:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundExperienceOrbPickup,
			Position:  vec64To32(pos),
		})
		return
	case sound.MusicDiscPlay:
		switch so.DiscType {
		case sound.Disc13():
			pk.SoundType = packet.SoundEventRecord13
		case sound.DiscCat():
			pk.SoundType = packet.SoundEventRecordCat
		case sound.DiscBlocks():
			pk.SoundType = packet.SoundEventRecordBlocks
		case sound.DiscChirp():
			pk.SoundType = packet.SoundEventRecordChirp
		case sound.DiscFar():
			pk.SoundType = packet.SoundEventRecordFar
		case sound.DiscMall():
			pk.SoundType = packet.SoundEventRecordMall
		case sound.DiscMellohi():
			pk.SoundType = packet.SoundEventRecordMellohi
		case sound.DiscStal():
			pk.SoundType = packet.SoundEventRecordStal
		case sound.DiscStrad():
			pk.SoundType = packet.SoundEventRecordStrad
		case sound.DiscWard():
			pk.SoundType = packet.SoundEventRecordWard
		case sound.Disc11():
			pk.SoundType = packet.SoundEventRecord11
		case sound.DiscWait():
			pk.SoundType = packet.SoundEventRecordWait
		case sound.DiscOtherside():
			pk.SoundType = packet.SoundEventRecordOtherside
		case sound.DiscPigstep():
			pk.SoundType = packet.SoundEventRecordPigstep
		case sound.Disc5():
			pk.SoundType = packet.SoundEventRecord5
		case sound.DiscRelic():
			pk.SoundType = packet.SoundEventRecordRelic
		case sound.DiscCreator():
			pk.SoundType = packet.SoundEventRecordCreator
		case sound.DiscCreatorMusicBox():
			pk.SoundType = packet.SoundEventRecordCreatorMusicBox
		case sound.DiscPrecipice():
			pk.SoundType = packet.SoundEventRecordPrecipice
		case sound.DiscTears():
			pk.SoundType = packet.SoundEventRecordTears
		case sound.DiscLavaChicken():
			pk.SoundType = packet.SoundEventRecordLavaChicken
		case sound.DiscFlurry():
			pk.SoundType = packet.SoundEventRecordFlurry
		default:
			panic(fmt.Errorf("disc (%v) does not have sound", so.DiscType.String()))
		}
		s.writePacket(&packet.PlaySound{
			SoundName: pk.SoundType,
			Position:  vec64To32(pos),
			Volume:    1,
			Pitch:     1,
			Handle:    protocol.Option(so.Handle),
		})
		return
	case sound.MusicDiscEnd:
		// Stops the disc music by the handle it was started with (PlaySound above). The old
		// LevelSoundEvent RecordNull did not stop it. Needs gophertunnel PR #549 (the update's
		// variant index), or the client crashes on this packet.
		s.writePacket(&packet.ClientboundUpdateSoundData{
			ServerSoundHandle: so.Handle,
			Update:            protocol.SoundDataUpdate{Type: protocol.SoundDataUpdateStop},
		})
		return
	case sound.FireCharge:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundBlazeFireball,
			Position:  vec64To32(pos),
		})
		return
	case sound.ComposterEmpty:
		pk.SoundType = packet.SoundEventComposterEmpty
	case sound.ComposterFill:
		pk.SoundType = packet.SoundEventComposterFill
	case sound.ComposterFillLayer:
		pk.SoundType = packet.SoundEventComposterFillLayer
	case sound.ComposterReady:
		pk.SoundType = packet.SoundEventComposterReady
	case sound.BellRing:
		pk.SoundType = packet.SoundEventBell
	case sound.RespawnAnchorCharge:
		pk.SoundType = packet.SoundEventRespawnAnchorCharge
	case sound.RespawnAnchorDeplete:
		pk.SoundType = packet.SoundEventRespawnAnchorDeplete
	case sound.RespawnAnchorSetSpawn:
		pk.SoundType = packet.SoundEventRespawnAnchorSetSpawn
	case sound.MaceSmashAir:
		pk.SoundType = packet.SoundEventMaceSmashAir
	case sound.MaceSmashGround:
		pk.SoundType = packet.SoundEventMaceSmashGround
	case sound.MaceHeavySmashGround:
		pk.SoundType = packet.SoundEventMaceHeavySmashGround
	case sound.CopperBulbTurnOn:
		pk.SoundType = packet.SoundEventCopperBulbTurnOn
	case sound.CopperBulbTurnOff:
		pk.SoundType = packet.SoundEventCopperBulbTurnOff
	case sound.PowerOn:
		pk.SoundType = packet.SoundEventPowerOn
	case sound.PowerOff:
		pk.SoundType = packet.SoundEventPowerOff
	case sound.LecternBookPlace:
		pk.SoundType = packet.SoundEventLecternBookPlace
	case sound.Totem:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventSoundTotemUsed,
			Position:  vec64To32(pos),
		})
		return
	case sound.ShulkerBoxClose:
		pk.SoundType = packet.SoundEventShulkerBoxClosed
	case sound.ShulkerBoxOpen:
		pk.SoundType = packet.SoundEventShulkerBoxOpen
	case sound.DecoratedPotInserted:
		s.writePacket(&packet.PlaySound{
			SoundName: "block.decorated_pot.insert",
			Position:  vec64To32(pos),
			Volume:    1,
			Pitch:     0.7 + 0.5*float32(so.Progress),
		})
		return
	case sound.DecoratedPotInsertFailed:
		pk.SoundType = packet.SoundEventDecoratedPotInsertFail
	case sound.Custom:
		s.writePacket(&packet.PlaySound{
			SoundName: so.Name,
			Position:  vec64To32(pos),
			Volume:    float32(so.Volume),
			Pitch:     float32(so.Pitch),
		})
		return
	case sound.LightningExplode:
		s.writePacket(&packet.PlaySound{
			SoundName: "ambient.weather.lightning.impact",
			Position:  vec64To32(pos),
			Volume:    1,
			Pitch:     0.7,
		})
		return
	case sound.LightningThunder:
		s.writePacket(&packet.PlaySound{
			SoundName: "ambient.weather.thunder",
			Position:  vec64To32(pos),
			Volume:    1,
			Pitch:     1.0,
		})
		return
	}
	s.writePacket(pk)
}

// PlaySound plays a world.Sound to the client. The volume is not dependent on the distance to the source if it is a
// sound of the LevelSoundEvent packet.
func (s *Session) PlaySound(t world.Sound, pos mgl64.Vec3) {
	if s == Nop {
		return
	}
	s.playSound(pos, t, true)
}

// ViewSound ...
func (s *Session) ViewSound(pos mgl64.Vec3, soundType world.Sound) {
	s.playSound(pos, soundType, false)
}

// OpenSign ...
func (s *Session) OpenSign(pos cube.Pos, frontSide bool) {
	blockPos := protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}
	s.writePacket(&packet.OpenSign{
		Position:  blockPos,
		FrontSide: frontSide,
	})
}

// ViewFurnaceUpdate updates a furnace for the associated session based on previous times.
func (s *Session) ViewFurnaceUpdate(prevCookTime, cookTime, prevRemainingFuelTime, remainingFuelTime, prevMaxFuelTime, maxFuelTime time.Duration) {
	if prevCookTime != cookTime {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataFurnaceTickCount,
			Value:    int32(cookTime.Milliseconds() / 50),
		})
	}

	if prevRemainingFuelTime != remainingFuelTime {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataFurnaceLitTime,
			Value:    int32(remainingFuelTime.Milliseconds() / 50),
		})
	}

	if prevMaxFuelTime != maxFuelTime {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataFurnaceLitDuration,
			Value:    int32(maxFuelTime.Milliseconds() / 50),
		})
	}
}

// ViewBrewingUpdate updates a brewing stand for the associated session based on previous times.
func (s *Session) ViewBrewingUpdate(prevBrewTime, brewTime time.Duration, prevFuelAmount, fuelAmount, prevFuelTotal, fuelTotal int32) {
	if prevBrewTime != brewTime {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataBrewingStandBrewTime,
			Value:    int32(brewTime.Milliseconds() / 50),
		})
	}

	if prevFuelAmount != fuelAmount {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataBrewingStandFuelAmount,
			Value:    fuelAmount,
		})
	}

	if prevFuelTotal != fuelTotal {
		s.writePacket(&packet.ContainerSetData{
			WindowID: byte(s.openedWindowID.Load()),
			Key:      packet.ContainerDataBrewingStandFuelTotal,
			Value:    fuelTotal,
		})
	}
}

// ViewBlockUpdate ...
func (s *Session) ViewBlockUpdate(pos cube.Pos, b world.Block, layer int) {
	if layer == 0 {
		if previews := s.blockPreviews.Load(); previews != nil {
			if preview := (*previews)[pos]; preview != nil {
				b = preview
			}
		}
	}
	blockPos := protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}
	s.writePacket(&packet.UpdateBlock{
		Position:          blockPos,
		NewBlockRuntimeID: s.br.BlockRuntimeID(b),
		Flags:             packet.BlockUpdateNetwork,
		Layer:             uint32(layer),
	})
	if v, ok := b.(world.NBTer); ok {
		if nbtData := world.NetworkNBT(v); nbtData != nil {
			nbtData["x"], nbtData["y"], nbtData["z"] = int32(pos.X()), int32(pos.Y()), int32(pos.Z())
			s.writePacket(&packet.BlockActorData{
				Position: blockPos,
				NBTData:  nbtData,
			})
		}
	}
}

// ViewEntityAction ...
func (s *Session) ViewEntityAction(e world.Entity, a world.EntityAction) {
	switch act := a.(type) {
	case interface{ BoatRowTimes() (float32, float32) }: // entity.BoatRowAction (Crossfly Full)
		if s.drivenBySelf(e) {
			return // the driver's client turns its own paddles
		}
		// The paddles turn from the boat's row-time actor data. Animate 128/129 (row right/left) are not in the
		// Animate action enum since 1.26.70 (NoAction, Swing, WakeUp, CriticalHit, MagicCriticalHit), and a
		// 1.26.71 client drops the connection on them ("invalid enum value", packet 44).
		left, right := act.BoatRowTimes()
		s.writePacket(&packet.SetActorData{
			EntityRuntimeID: s.entityRuntimeID(e),
			EntityMetadata: protocol.EntityMetadata{
				protocol.EntityDataKeyRowTimeLeft:  left,
				protocol.EntityDataKeyRowTimeRight: right,
			},
		})
	case entity.SwingArmAction:
		if _, ok := e.(Controllable); ok {
			if s.entityRuntimeID(e) == selfEntityRuntimeID && s.swingingArm.Load() {
				return
			}
			hand := uint8(protocol.HandSlotMainHand)
			if act.OffHand {
				hand = protocol.HandSlotOffHand
			}
			s.writePacket(&packet.Animate{
				ActionType:      packet.AnimateActionSwingArm,
				EntityRuntimeID: s.entityRuntimeID(e),
				Hand:            hand,
			})
			return
		}
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventStartAttacking,
		})
	case entity.HurtAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventHurt,
		})
	case entity.CriticalHitAction:
		if act.Count <= 0 {
			act.Count = 55
		}
		s.writePacket(&packet.Animate{
			ActionType:      packet.AnimateActionCriticalHit,
			EntityRuntimeID: s.entityRuntimeID(e),
			Data:            float32(act.Count),
		})
	case entity.EnchantedHitAction:
		if act.Count <= 0 {
			act.Count = 15
		}
		s.writePacket(&packet.Animate{
			ActionType:      packet.AnimateActionMagicCriticalHit,
			EntityRuntimeID: s.entityRuntimeID(e),
			Data:            float32(act.Count),
		})
	case entity.DeathAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventDeath,
		})
	case entity.StackSizeAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventUpdateStackSize,
			EventData:       int32(act.Count),
		})
	case entity.PickedUpAction:
		s.writePacket(&packet.TakeItemActor{
			ItemEntityRuntimeID:  s.entityRuntimeID(e),
			TakerEntityRuntimeID: s.entityRuntimeID(act.Collector),
		})
	case entity.ArrowShakeAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventShake,
			EventData:       int32(act.Duration.Milliseconds() / 50),
		})
	case entity.FireworkExplosionAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventFireworksExplode,
		})
	case entity.EatAction:
		if user, ok := e.(item.User); ok {
			held, _ := user.HeldItems()
			it := held.Item()
			if held.Empty() {
				// This can happen sometimes if the user switches between items very quickly, so just ignore the action.
				return
			}
			if _, ok := it.(item.Consumable); !ok {
				// Not consumable, refer to the comment above.
				return
			}
			rid, meta, _ := world.ItemRuntimeID(it)
			s.writePacket(&packet.ActorEvent{
				EntityRuntimeID: s.entityRuntimeID(e),
				EventType:       packet.ActorEventFeed,
				// It's a little weird how the runtime ID is still shifted 16 bits to the left here, given the
				// runtime ID already includes the meta, but it seems to work.
				EventData: (rid << 16) | int32(meta),
			})
		}
	case entity.TotemUseAction:
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventTalismanActivate,
		})
	case interface{ TNTMinecartPrimed() }: // entity.MinecartPrimeAction (Crossfly Full)
		s.writePacket(&packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       packet.ActorEventCartWithPrimeTNT,
		})
	case interface{ ActorEvent() uint8 }:
		// Mob actions that are plain actor events (packet.ActorEvent*): a
		// sheep eating grass, the elder guardian curse, the dragon breath...
		pk := &packet.ActorEvent{
			EntityRuntimeID: s.entityRuntimeID(e),
			EventType:       act.ActorEvent(),
		}
		if d, ok := act.(interface{ ActorEventData() int32 }); ok {
			pk.EventData = d.ActorEventData() // a leash snapping
		}
		s.writePacket(pk)
	}
}

// ViewEntityState ...
func (s *Session) ViewEntityState(e world.Entity) {
	if t, ok := textEntity(e); ok {
		if id := s.entityRuntimeID(e); id != 0 && !s.entityHidden(e) {
			s.viewText(t, id, t.Position())
		}
		return
	}
	// Unlike BDS, which sends only changed properties, all synced property
	// values go out every time: the client keeps the last value of each.
	s.writePacket(&packet.SetActorData{
		EntityRuntimeID:  s.entityRuntimeID(e),
		EntityMetadata:   s.entityMetadata(e),
		EntityProperties: entityProperties(e),
	})
}

// entityMetadata returns the metadata of an entity as viewed by the session, including any overrides
// applied through its ViewLayer.
func (s *Session) entityMetadata(e world.Entity) protocol.EntityMetadata {
	metadata := s.parseEntityMetadata(e)
	if s.viewLayer == nil {
		return metadata
	}
	nt, ntSet := s.viewLayer.NameTag(e)
	as, asSet := s.viewLayer.AlwaysShowNameTag(e)
	if ntSet || asSet {
		nameTag, alwaysShow, _ := nameTagState(e)
		if ntSet {
			nameTag = nt
		}
		if asSet {
			alwaysShow = as
		}
		writeNameTagMetadata(metadata, nameTag, alwaysShow)
	}
	if st, ok := s.viewLayer.ScoreTag(e); ok {
		metadata[protocol.EntityDataKeyScore] = st
	}
	if visibility := s.viewLayer.Visibility(e); visibility.EnforceVisibility() {
		if visibility == world.EnforceInvisible() {
			metadata.SetFlag(protocol.EntityDataKeyFlags, protocol.EntityDataFlagInvisible)
		} else {
			metadata.UnsetFlag(protocol.EntityDataKeyFlags, protocol.EntityDataFlagInvisible)
		}
	}
	return metadata
}

// ViewEntityAnimation ...
func (s *Session) ViewEntityAnimation(e world.Entity, a world.EntityAnimation) {
	s.writePacket(&packet.AnimateEntity{
		Animation:     a.Name(),
		NextState:     a.NextState(),
		StopCondition: a.StopCondition(),
		Controller:    a.Controller(),
		EntityRuntimeIDs: []uint64{
			s.entityRuntimeID(e),
		},
	})
}

// CloseContainer ...
func (s *Session) CloseContainer(tx *world.Tx) {
	s.closeCurrentContainer(tx, false)
}

// CloseBlockContainerAt closes the player's open block container if it is the one at pos.
func (s *Session) CloseBlockContainerAt(tx *world.Tx, pos cube.Pos) {
	if s.containerOpened.Load() && *s.openedPos.Load() == pos {
		s.closeCurrentContainer(tx, false)
	}
}

// OpenBlockContainer ...
func (s *Session) OpenBlockContainer(pos cube.Pos, tx *world.Tx) {
	// One click on a trader can also use the block behind it. Opening that block would end the
	// trade server-side while the client keeps the trading window, after which the two disagree
	// about the open window and no container opens again.
	if t := s.trade.Load(); t != nil && time.Since(t.opened) < time.Second {
		return
	}
	if s.containerPresent(tx) && *s.openedPos.Load() == pos {
		return
	}
	s.closeCurrentContainer(tx, false)

	b := tx.Block(pos)
	if container, ok := b.(block.Container); ok {
		s.openNormalContainer(container, pos, tx)
		return
	}
	containerType, ok := blockContainerType(b)
	if !ok {
		return
	}
	// We hit a special kind of window like beacons, which are not actually opened server-side.
	nextID := s.nextWindowID()
	s.openedContainerID.Store(uint32(containerType))
	// The client does not send a ContainerClose packet for lecterns.
	if _, lectern := b.(block.Lectern); !lectern {
		inv := inventory.New(1, nil)
		if enderChest, ok := b.(block.EnderChest); ok {
			enderChest.AddViewer(tx, pos)

			inv, s.openedEnderChest = s.enderChest, enderChest
			defer s.sendInv(inv, uint32(nextID))
		}
		s.openedWindow.Store(inv)
		s.openedPos.Store(&pos)
		s.openedWorld.Store(tx.World())
		s.containerOpened.Store(true)
	}

	s.writePacket(&packet.ContainerOpen{
		WindowID:                nextID,
		ContainerType:           containerType,
		ContainerPosition:       protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])},
		ContainerEntityUniqueID: -1,
	})
}

// blockContainerType returns the container type used to open a block that has a window, but that is not a
// block.Container. It returns false if the block has no such window.
func blockContainerType(b world.Block) (byte, bool) {
	switch b.(type) {
	case block.CraftingTable:
		return protocol.ContainerTypeWorkbench, true
	case block.EnchantingTable:
		return protocol.ContainerTypeEnchantment, true
	case block.Anvil:
		return protocol.ContainerTypeAnvil, true
	case block.Beacon:
		return protocol.ContainerTypeBeacon, true
	case block.Lectern:
		return protocol.ContainerTypeLectern, true
	case block.Loom:
		return protocol.ContainerTypeLoom, true
	case block.Grindstone:
		return protocol.ContainerTypeGrindstone, true
	case block.Stonecutter:
		return protocol.ContainerTypeStonecutter, true
	case block.SmithingTable:
		return protocol.ContainerTypeSmithingTable, true
	case block.EnderChest:
		return protocol.ContainerTypeContainer, true
	}
	return 0, false
}

// openNormalContainer opens a normal container that can hold items in it server-side.
func (s *Session) openNormalContainer(b block.Container, pos cube.Pos, tx *world.Tx) {
	b.AddViewer(s, tx, pos) // Paired chests might update the block here.
	b = tx.Block(pos).(block.Container)

	nextID := s.nextWindowID()
	var containerType byte
	switch b.(type) {
	case block.Furnace:
		containerType = protocol.ContainerTypeFurnace
	case block.BrewingStand:
		containerType = protocol.ContainerTypeBrewingStand
	case block.BlastFurnace:
		containerType = protocol.ContainerTypeBlastFurnace
	case block.Smoker:
		containerType = protocol.ContainerTypeSmoker
	case block.Hopper:
		containerType = protocol.ContainerTypeHopper
	case dispenserContainer: // block.Dispenser (Crossfly Full)
		containerType = protocol.ContainerTypeDispenser
		if dropper, _ := b.(dispenserContainer).DispenserContainer(); dropper {
			containerType = protocol.ContainerTypeDropper
		}
	}

	inv := b.Inventory(tx, pos)
	s.openedWindow.Store(inv)
	s.openedPos.Store(&pos)
	s.openedWorld.Store(tx.World())
	s.openedContainerID.Store(uint32(containerType))
	s.containerOpened.Store(true)
	s.writePacket(&packet.ContainerOpen{
		WindowID:                nextID,
		ContainerType:           containerType,
		ContainerPosition:       protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])},
		ContainerEntityUniqueID: -1,
	})
	s.sendInv(inv, uint32(nextID))
}

// ViewSlotChange ...
func (s *Session) ViewSlotChange(slot int, newItem item.Stack) {
	if !s.containerOpened.Load() {
		return
	}
	if s.inTransaction.Load() {
		// Don't send slot changes to the player itself.
		return
	}
	s.writePacket(&packet.InventorySlot{
		WindowID: s.openedWindowID.Load(),
		Slot:     uint32(slot),
		NewItem:  instanceFromItem(s.br, newItem),
	})
}

// ViewBlockAction ...
func (s *Session) ViewBlockAction(pos cube.Pos, a world.BlockAction) {
	blockPos := protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}
	switch t := a.(type) {
	case block.OpenAction:
		s.writePacket(&packet.BlockEvent{
			Position:  blockPos,
			EventType: packet.BlockEventChangeChestState,
			EventData: 1,
		})
	case block.CloseAction:
		s.writePacket(&packet.BlockEvent{
			Position:  blockPos,
			EventType: packet.BlockEventChangeChestState,
		})
	case block.EndGatewayBeamAction:
		// EndGatewayBlockActor::teleportEntity: blockEvent(pos, 1, 0) shows the cooldown beam.
		s.writePacket(&packet.BlockEvent{
			Position:  blockPos,
			EventType: 1,
		})
	case block.StartCrackAction:
		if t.BreakTime <= 0 {
			// An instant break has no cracking to animate, and encoding the crack speed would divide by zero.
			break
		}
		// BDS sends the crack speed twice: the start, then at once an update with the same speed
		// (ServerPlayerBlockUseHandler). With only the start, a Bedrock client drew the cracks of the
		// block it breaks itself too slowly: far from done when the block broke.
		data := crackSpeed(t.BreakTime, t.Progress)
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventStartBlockCracking,
			Position:  vec64To32(pos.Vec3()),
			EventData: data,
		})
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventUpdateBlockCracking,
			Position:  vec64To32(pos.Vec3()),
			EventData: data,
		})
	case block.StopCrackAction:
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventStopBlockCracking,
			Position:  vec64To32(pos.Vec3()),
			EventData: 0,
		})
	case block.ContinueCrackAction:
		if t.BreakTime <= 0 {
			break
		}
		s.writePacket(&packet.LevelEvent{
			EventType: packet.LevelEventUpdateBlockCracking,
			Position:  vec64To32(pos.Vec3()),
			EventData: crackSpeed(t.BreakTime, t.Progress),
		})
	case block.BellRingAction:
		s.writePacket(&packet.BlockActorData{Position: blockPos, NBTData: map[string]any{
			"id": "Bell", "x": blockPos.X(), "y": blockPos.Y(), "z": blockPos.Z(),
			"Ringing": uint8(1), "Ticks": int32(0), "Direction": t.Direction,
		}})
	case block.DecoratedPotWobbleAction:
		nbt := t.DecoratedPot.EncodeNBT()
		nbt["x"], nbt["y"], nbt["z"] = blockPos.X(), blockPos.Y(), blockPos.Z()
		nbt["animation"] = boolByte(t.Success) + 1
		s.writePacket(&packet.BlockActorData{
			Position: blockPos,
			NBTData:  nbt,
		})
	}
}

// ViewEmote ...
func (s *Session) ViewEmote(player world.Entity, emote uuid.UUID) {
	flags := byte(packet.EmoteFlagServerSide)
	if s.emoteChatMuted {
		flags |= packet.EmoteFlagMuteChat
	}
	s.writePacket(&packet.Emote{
		EntityRuntimeID: s.entityRuntimeID(player),
		EmoteID:         emote.String(),
		Flags:           flags,
	})
}

// ViewSkin ...
func (s *Session) ViewSkin(e world.Entity) {
	if v, ok := e.(Controllable); ok {
		sk := skinToProtocol(v.Skin())
		// Named, as Geyser sends it: vanilla clients did not draw a changed skin without the name.
		s.writePacket(&packet.PlayerSkin{
			UUID:        v.UUID(),
			Skin:        sk,
			NewSkinName: sk.SkinID,
		})
	}
}

// ViewWorldSpawn ...
func (s *Session) ViewWorldSpawn(pos cube.Pos) {
	blockPos := protocol.BlockPos{int32(pos[0]), int32(pos[1]), int32(pos[2])}
	s.writePacket(&packet.SetSpawnPosition{
		SpawnType:     packet.SpawnTypeWorld,
		Position:      blockPos,
		Dimension:     packet.DimensionOverworld,
		SpawnPosition: blockPos,
	})
}

// ViewWeather ...
func (s *Session) ViewWeather(raining, thunder bool) {
	pk := &packet.LevelEvent{
		EventType: packet.LevelEventStopRaining,
	}
	if raining {
		pk.EventType, pk.EventData = packet.LevelEventStartRaining, int32(rand.IntN(50000)+10000)
	}
	s.writePacket(pk)

	pk = &packet.LevelEvent{
		EventType: packet.LevelEventStopThunderstorm,
	}
	if thunder {
		pk.EventType, pk.EventData = packet.LevelEventStartThunderstorm, int32(rand.IntN(50000)+10000)
	}
	s.writePacket(pk)
}

// ViewEntityWake ...
func (s *Session) ViewEntityWake(e world.Entity) {
	s.writePacket(&packet.Animate{
		EntityRuntimeID: s.entityRuntimeID(e),
		ActionType:      packet.AnimateActionStopSleep,
	})
}

// nextWindowID produces the next window ID for a new window. It is an int of 1-99.
func (s *Session) nextWindowID() byte {
	if s.openedWindowID.CompareAndSwap(99, 1) {
		return 1
	}
	return byte(s.openedWindowID.Add(1))
}

// closeWindow closes the container window currently opened. If no window is open, closeWindow will do
// nothing.
func (s *Session) closeWindow(clientRequested bool) bool {
	if !s.containerOpened.CompareAndSwap(true, false) {
		return false
	}
	containerType := byte(s.openedContainerID.Load())
	windowID := byte(s.openedWindowID.Load())

	s.openedContainerID.Store(0)
	s.openedWindow.Store(inventory.New(1, nil))
	s.openedWorld.Store(nil)
	if id := s.openedVirtual.Swap(0); id != 0 {
		if !clientRequested {
			s.writePacket(&packet.VirtualContainerClose{
				SessionID: id,
				Kind:      packet.VirtualContainerCloseKindRequest,
				Cause:     packet.VirtualContainerCloseCauseServerRequested,
			})
		}
		return true
	}
	if !clientRequested {
		s.writePacket(&packet.ContainerClose{
			WindowID:      windowID,
			ContainerType: containerType,
			ServerSide:    true,
		})
	}
	return true
}

// entityRuntimeID returns the runtime ID of the entity passed.
// noinspection GoCommentLeadingSpace
func (s *Session) entityRuntimeID(e world.Entity) uint64 {
	return s.handleRuntimeID(e.H())
}

func (s *Session) handleRuntimeID(e *world.EntityHandle) uint64 {
	if e == nil {
		return 0
	}
	s.entityMutex.RLock()
	defer s.entityMutex.RUnlock()

	if id, ok := s.entityRuntimeIDs[e]; ok {
		return id
	}
	s.conf.Log.Debug("entity runtime ID not found", "UUID", e.UUID().String())
	return 0
}

// entityFromRuntimeID attempts to return an entity by its runtime ID. False is returned if no entity with the
// ID could be found.
func (s *Session) entityFromRuntimeID(id uint64) (*world.EntityHandle, bool) {
	s.entityMutex.RLock()
	e, ok := s.entities[id]
	s.entityMutex.RUnlock()
	return e, ok
}

// vec32To64 converts a mgl32.Vec3 to a mgl64.Vec3.
// finiteVec32 reports whether every component of v is finite.
func finiteVec32(v mgl32.Vec3) bool {
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return false
		}
	}
	return true
}

func vec32To64(vec3 mgl32.Vec3) mgl64.Vec3 {
	return mgl64.Vec3{float64(vec3[0]), float64(vec3[1]), float64(vec3[2])}
}

// vec64To32 converts a mgl64.Vec3 to a mgl32.Vec3.
func vec64To32(vec3 mgl64.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{float32(vec3[0]), float32(vec3[1]), float32(vec3[2])}
}

// vec2To32 converts a mgl64.Vec2 to a mgl32.Vec2.
func vec2To32(vec2 mgl64.Vec2) mgl32.Vec2 {
	return mgl32.Vec2{float32(vec2[0]), float32(vec2[1])}
}

// blockPosFromProtocol ...
func blockPosFromProtocol(pos protocol.BlockPos) cube.Pos {
	return cube.Pos{int(pos.X()), int(pos.Y()), int(pos.Z())}
}

// faceFromProtocol converts a block face sent by a client to a cube.Face. An error is returned if no such face exists.
func faceFromProtocol(face int32) (cube.Face, error) {
	if face < int32(cube.FaceDown) || face > int32(cube.FaceEast) {
		return 0, fmt.Errorf("invalid block face %v", face)
	}
	return cube.Face(face), nil
}

// boolByte returns 1 if the bool passed is true, or 0 if it is false.
func boolByte(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// abs ...
func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// playNamedSound plays a sound by its resource pack name, as /playsound does.
func (s *Session) playNamedSound(pos mgl64.Vec3, name string, volume, pitch float32) {
	s.writePacket(&packet.PlaySound{SoundName: name, Position: vec64To32(pos), Volume: volume, Pitch: pitch})
}

// CountsForContainerPower excludes spectators from trapped-chest opener counts.
func (s *Session) CountsForContainerPower(tx *world.Tx) bool {
	if s.ent == nil {
		return false
	}
	e, ok := s.ent.Entity(tx)
	if !ok {
		return false
	}
	c, ok := e.(interface{ GameMode() world.GameMode })
	return ok && c.GameMode() != world.GameModeSpectator
}

// dispenserContainer is a dispenser or dropper (block.Dispenser, part of Crossfly Full).
type dispenserContainer interface {
	DispenserContainer() (dropper bool, customName string)
}

// crackSpeed is the crack speed of a block cracking event: the part of the block broken per tick times
// 65535, floored, as BDS sends it (floor(GameMode::getDestroyRate * 65535)). Without a progress it is
// worked out from the break time, which is rounded up to whole ticks.
func crackSpeed(breakTime time.Duration, progress float64) int32 {
	if progress > 0 && !math.IsInf(progress, 0) {
		return int32(math.Floor(min(progress, 1) * 65535))
	}
	return int32(65535 / (breakTime.Seconds() * 20))
}
