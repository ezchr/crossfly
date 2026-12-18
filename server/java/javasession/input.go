package javasession

import (
	"github.com/ezchr/go-mcjava/play"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// inputState is the client input the session keeps between packets.
type inputState struct {
	sneaking bool
	jumping  bool
	// rideMove is the movement keys of the last player_input (x = left, y = forwards), given
	// again with every look while riding: the client sends its keys only when they change.
	rideMove  mgl64.Vec2
	breaking  bool
	breakFace cube.Face
	breakPos  cube.Pos
	// eatStart is when the player started eating or drinking (zero when not): Java clients never
	// say they finished, so the server finishes it, as vanilla does (continueEating).
	eatStart time.Time
	// swingOwed is set by a packet after which a 26.3 client swings its arm (and so sends punch):
	// using an item, on a block or an entity, attacking, digging, dropping. That punch is the swing
	// of that action, not a swing at the air. Read loop only.
	swingOwed bool
	// lastDig is when the client last started, stopped or aborted breaking a block (read loop only).
	lastDig time.Time
	// lastUseOn is when the client last sent use_item_on (read loop only; bridge_assist.go).
	lastUseOn time.Time
	// attack is the attack cooldown of Java's attack sounds (attack_clock.go; player tasks only).
	attack attackClock
}

// validFace reports whether a face from the client is one of the six.
func validFace(f cube.Face) bool { return f >= cube.FaceDown && f <= cube.FaceEast }

// clamp01 keeps a click position component within the block (NaN becomes 0.5).
func clamp01(v float32) float64 {
	if v != v {
		return 0.5
	}
	return float64(max(0, min(1, v)))
}

// Java player_action actions.
const (
	actionStartDestroy = iota
	actionChangeDestroyDirection
	actionAbortDestroy
	actionStopDestroy
	actionDropAll
	actionDropItem
	actionReleaseUseItem
	actionCancelUseItem
	actionSwapOffhand
	actionStab
)

// Java player_input flags.
const (
	inputForward  = 1
	inputBackward = 2
	inputLeft     = 4
	inputRight    = 8
	inputJump     = 16
	inputShift    = 32
)

// Java player_command actions.
const (
	commandStopSleeping = iota
	commandStartSprinting
	commandStopSprinting
	commandStartRidingJump
	commandStopRidingJump
	commandOpenInventory
	commandStartFallFlying
)

// handleInput handles the client's world interaction packets.
func (s *Session) handleInput(id int32, body []byte) (bool, error) {
	r := wire.NewReader(body)
	switch id {
	case v778.ServerboundPlayPlayerAction:
		action := play.PlayerAction(s.ver, r.VarInt()) // the newest numbering
		x, y, z := r.Position()
		face := cube.Face(r.Byte())
		seq := r.VarInt()
		if r.Err != nil || !validFace(face) {
			return true, r.Err
		}
		pos := cube.Pos{x, y, z}
		s.fxDestroyAction(action, pos)
		switch action {
		case actionStartDestroy, actionAbortDestroy, actionStopDestroy, actionDropAll, actionDropItem:
			s.input.swingOwed = true
		}
		switch action {
		case actionStartDestroy, actionAbortDestroy, actionStopDestroy:
			s.input.lastDig = time.Now()
		}
		s.do(func(tx *world.Tx, c session.Controllable) {
			// Bedrock clients drive the breaking animation with start/continue/stop and send the
			// actual break separately (Dragonfly's BreakBlock). A Java client breaks on START in
			// creative and when the block breaks within a tick (flowers, torches, instamining), and
			// otherwise says STOP when it finished breaking the block it STARTed on.
			switch action {
			case actionStartDestroy:
				if c.GameMode().CreativeInventory() {
					c.BreakBlock(pos)
					return
				}
				if bt, ok := c.(interface{ BreakTime(cube.Pos) time.Duration }); ok && bt.BreakTime(pos) <= time.Second/20 {
					c.BreakBlock(pos)
					s.input.breaking = false
					return
				}
				c.StartBreaking(pos, face)
				s.input.breaking, s.input.breakFace, s.input.breakPos = true, face, pos
			case actionAbortDestroy:
				c.AbortBreaking()
				s.input.breaking = false
			case actionStopDestroy:
				// Only the block being broken: a STOP for any other position (or without a START)
				// would break blocks without breaking them.
				if !s.input.breaking || pos != s.input.breakPos {
					return
				}
				// Like vanilla Java's server (ServerPlayerGameMode): the block breaks if the server's own
				// progress is at least 70% (leeway for lag). If the client says it finished earlier (a
				// nuker, instamine), the block stays and is sent back; the server keeps breaking it every
				// tick while the client keeps mining and breaks it at 100%.
				if bp, ok := c.(interface{ BreakingProgress() (float64, bool) }); ok {
					if progress, breaking := bp.BreakingProgress(); breaking && progress < 0.7 {
						s.ViewBlockUpdate(pos, tx.Block(pos), 0)
						return
					}
				}
				c.FinishBreaking()
				c.BreakBlock(pos)
				s.input.breaking = false
			case actionReleaseUseItem:
				s.releaseUseItem(c)
			case actionCancelUseItem:
				c.CancelUsingItem()
			case actionDropAll, actionDropItem:
				s.dropHeldItem(c, action == actionDropAll)
			case actionSwapOffhand:
				s.swapHands(c)
			}
		})
		s.ackBlock(seq)
	case v778.ServerboundPlayUseItemOn:
		hand := r.VarInt()
		x, y, z := r.Position()
		face := cube.Face(r.VarInt())
		cx, cy, cz := r.Float32(), r.Float32(), r.Float32()
		r.Bool() // inside block
		r.Bool() // world border hit
		seq := r.VarInt()
		if r.Err != nil || !validFace(face) {
			return true, r.Err
		}
		s.input.swingOwed = true
		s.input.lastUseOn = time.Now()
		if hand == 1 {
			// The off hand: a Java client sends it after the main hand did nothing, as vanilla's
			// ServerPlayerGameMode.useItemOn with the off hand item. No block is activated with it.
			pos := cube.Pos{x, y, z}
			click := mgl64.Vec3{clamp01(cx), clamp01(cy), clamp01(cz)}
			s.do(func(tx *world.Tx, c session.Controllable) {
				if _, off := c.HeldItems(); off.Empty() {
					return
				}
				c.UseOffHand(func() { c.UseItemOnBlock(pos, face, click) })
				s.resendHeldItem()
			})
		} else if hand == 0 {
			pos := cube.Pos{x, y, z}
			// The click position is within the block; clamp what a hostile client sends (NaN too).
			click := mgl64.Vec3{clamp01(cx), clamp01(cy), clamp01(cz)}
			s.fxUsedOn(pos)
			s.do(func(tx *world.Tx, c session.Controllable) {
				held, _ := c.HeldItems()
				bedrockOnly := bedrockOnlyUse(tx.Block(pos), held)
				swings := s.selfSwingCount().Load()
				c.UseItemOnBlock(pos, face, click)
				s.resendHeldItem()
				if bedrockOnly && s.selfSwingCount().Load() != swings {
					s.swingSelf() // the client did not swing: Java does nothing here
				}
			})
		}
		s.ackBlock(seq)
	case v778.ServerboundPlayUseItem:
		hand := r.VarInt()
		seq := r.VarInt()
		yaw, pitch := r.Float32(), r.Float32()
		if r.Err != nil {
			return true, r.Err
		}
		s.input.swingOwed = true
		if hand == 0 {
			s.fxUsedItem()
			// A click that hit nothing: Bedrock's placement help may have a block for it.
			assist := s.bridgeAssist && time.Since(s.input.lastUseOn) > bridgeAssistUseOnGap
			s.do(func(tx *world.Tx, c session.Controllable) {
				if assist && s.bridgeAssistUse(tx, c, yaw, pitch) {
					return
				}
				c.UseItem()
				if held, _ := c.HeldItems(); c.UsingItem() && isConsumable(held) {
					s.input.eatStart = time.Now()
				}
			})
		}
		s.ackBlock(seq)
	case v778.ServerboundPlayAttack:
		target := r.VarInt()
		if r.Err != nil {
			return true, r.Err
		}
		s.input.swingOwed = true
		if soundLog {
			s.log.Info("java in: attack", "target", target)
		}
		s.do(func(tx *world.Tx, c session.Controllable) {
			e, ok := s.entityByID(tx, target)
			if !ok {
				// A Java client attacks the ender dragon through its part entities.
				if e, ok = s.dragonPartHit(tx, target); !ok {
					s.log.Debug("attack: unknown target", "id", target)
					return
				}
			}
			s.input.attack.attack(c) // the strength of this attack, for its sounds
			// AttackEntity swings the arm itself when the attack is valid.
			hit := c.AttackEntity(e)
			s.log.Debug("attack", "target", target, "hit", hit)
		})
	case v778.ServerboundPlayPickItemFromBlock:
		// Middle click on a block: the same as a Bedrock block pick.
		x, y, z := r.Position()
		r.Bool() // include data (ctrl): Bedrock picks without it
		if r.Err != nil {
			return true, r.Err
		}
		pos := cube.Pos{x, y, z}
		s.do(func(tx *world.Tx, c session.Controllable) { c.PickBlock(pos) })
	case v778.ServerboundPlayClientTickEnd:
		s.input.swingOwed = false
	case v778.ServerboundPlayPunch:
		// 26.3 sends punch for every main-hand swing (ServerGamePacketListenerImpl.handlePunch only
		// swings): after a right click that placed a block or used an item too. Only a punch with
		// nothing before it in the client tick is a swing at the air; the others are the swing of
		// that action, and were played as a hit (the attack sound, the shield delay, punch-air
		// handlers). The client keeps punching while it holds the attack key on a block it mines:
		// that is the arm swinging too, not a miss.
		owed := s.input.swingOwed
		s.input.swingOwed = false
		// After a block breaks the client waits 5 ticks (destroyDelay) before it starts the next one,
		// still swinging every tick while the attack key is held: those swings belong to the mining too.
		// Played as misses, they were a burst of attack clicks after every block.
		mining := time.Since(s.input.lastDig) < 350*time.Millisecond
		if soundLog {
			s.log.Info("java in: punch", "owed", owed, "mining", mining)
		}
		s.do(func(tx *world.Tx, c session.Controllable) {
			s.input.attack.reset()                  // every punch starts the attack cooldown over (handlePunch)
			if owed || mining || s.input.breaking { // breaking is set in these tasks too (block_dig)
				c.SwingArm()
				return
			}
			c.PunchAir()
		})
	case v778.ServerboundPlayInteract:
		target := r.VarInt()
		hand := r.VarInt()
		cx, cy, cz := r.LpVec3() // where on the entity, relative to its position
		r.Bool()                 // sneaking
		if r.Err != nil {
			return true, r.Err
		}
		s.input.swingOwed = true
		if hand == 0 {
			clicked := mgl64.Vec3{cx, cy, cz}
			s.do(func(tx *world.Tx, c session.Controllable) {
				e, ok := s.entityByID(tx, target)
				if !ok {
					return
				}
				// As Dragonfly's Bedrock interact handler: using a rideable (a cushion, a boat)
				// also gets on it, in the seat nearest the click.
				used := false
				if at, ok := c.(interface {
					UseItemOnEntityAt(e world.Entity, clickPos mgl64.Vec3) bool
				}); ok {
					used = at.UseItemOnEntityAt(e, e.Position().Add(clicked))
				} else {
					used = c.UseItemOnEntity(e)
				}
				s.resendHeldItem()
				if used {
					if rideable, ok := e.(entity.Rideable); ok {
						if seat, ok := rideable.NextFreeSeatIndex(e.Position().Add(clicked)); ok {
							c.MountEntity(tx, rideable, seat)
						}
					}
				}
			})
		}
	case v778.ServerboundPlayPlayerInput:
		flags := r.Byte()
		if r.Err != nil {
			return true, r.Err
		}
		sneak, jump := flags&inputShift != 0, flags&inputJump != 0
		var move mgl64.Vec2
		if flags&inputLeft != 0 {
			move[0]++
		}
		if flags&inputRight != 0 {
			move[0]--
		}
		if flags&inputForward != 0 {
			move[1]++
		}
		if flags&inputBackward != 0 {
			move[1]--
		}
		s.input.rideMove = move
		s.do(func(tx *world.Tx, c session.Controllable) {
			if h := c.RidingEntityHandle(); h != nil {
				if e, ok := h.Entity(tx); ok {
					if rideable, ok := entity.RideableOf(e); ok {
						rot := c.Rotation()
						rideable.MoveInput(move, float32(rot.Yaw()), float32(rot.Pitch()))
					}
				}
			}
			if sneak && !s.input.sneaking && c.RidingEntityHandle() != nil && !entity.LocksRiders(tx, c) {
				// Java gets off a seat with the sneak key (Bedrock sends a leave-vehicle interact).
				c.DismountEntity(tx)
			}
			if sneak != s.input.sneaking {
				if sneak {
					c.StartSneaking()
				} else {
					c.StopSneaking()
				}
				s.input.sneaking = sneak
			}
			if jump && !s.input.jumping {
				c.Jump()
			}
			s.input.jumping = jump
		})
	case v778.ServerboundPlayPlayerCommand:
		r.VarInt() // entity id: always the player
		action := r.VarInt()
		data := r.VarInt()
		if r.Err != nil {
			return true, r.Err
		}
		s.do(func(tx *world.Tx, c session.Controllable) {
			switch action {
			case commandStartRidingJump: // data: the jump bar, 0..100
				vehicleJump(tx, c, float64(data)/100)
			case commandOpenInventory: // E while riding a horse
				s.openVehicleInventory(tx, c)
			case commandStopSleeping: // the Leave Bed button
				c.Wake()
			case commandStartSprinting:
				c.StartSprinting()
				if !c.Sprinting() {
					// Refused, as with too little food. A Java client that may fly sprints anyway and
					// adds its own sprint speed modifier; sending the speed again, without modifiers,
					// takes it off, so the player walks.
					s.SendSpeed(c.Speed())
				}
			case commandStopSprinting:
				c.StopSprinting()
			case commandStartFallFlying: // elytra
				s.startGliding(c)
			}
		})
	case v778.ServerboundPlayPaddleBoat:
		left, right := r.Bool(), r.Bool()
		if r.Err != nil {
			return true, r.Err
		}
		s.do(func(tx *world.Tx, c session.Controllable) { boatPaddle(tx, c, left, right) })
		return true, nil
	case v778.ServerboundPlayMoveVehicle:
		x, y, z := r.Float64(), r.Float64(), r.Float64()
		yaw, pitch := r.Float32(), r.Float32()
		if r.Err != nil {
			return true, r.Err
		}
		if !validMove(&mgl64.Vec3{x, y, z}, &[2]float32{yaw, pitch}) {
			return true, nil // ignored: the vehicle stays where the server has it
		}
		s.do(func(tx *world.Tx, c session.Controllable) {
			if at, ok := vehicleMove(tx, c, mgl64.Vec3{x, y, z}, float64(yaw), float64(pitch)); ok {
				s.snapBackVehicle(at, yaw, pitch) // stopped at a border column
			}
		})
		return true, nil
	case v778.ServerboundPlayClientCommand:
		if action := r.VarInt(); r.Err == nil && action == 0 { // perform respawn
			s.do(func(tx *world.Tx, c session.Controllable) { c.Respawn() })
		}
	default:
		return false, nil
	}
	return true, r.Err
}

// do runs f in the player's world transaction, logging unexpected failures.
func (s *Session) do(f func(tx *world.Tx, c session.Controllable)) {
	if err := s.withPlayer(f); err != nil && !stopped(err) {
		s.log.Debug("input", "err", err)
	}
}

// ackBlock tells the client the server handled its block action up to seq, so it drops its
// prediction (and shows the server's blocks instead).
func (s *Session) ackBlock(seq int32) {
	w := s.packet()
	w.VarInt(seq)
	s.queue(v778.ClientboundPlayBlockChangedAck, w)
}

// isConsumable reports whether a stack is food or a drink.
func isConsumable(s item.Stack) bool {
	_, ok := s.Item().(item.Consumable)
	return ok
}

// continueEating finishes eating or drinking once it took long enough. A Bedrock client says when
// it finished (a second UseItem, which Dragonfly waits for); a Java client does not, because a
// vanilla server finishes it by itself. The player then stops eating; if the client still holds
// the use key it starts the next one with a new use_item, as on vanilla.
func (s *Session) continueEating(c session.Controllable) {
	if s.input.eatStart.IsZero() {
		return
	}
	held, _ := c.HeldItems()
	cons, ok := held.Item().(item.Consumable)
	if !ok || !c.UsingItem() {
		s.input.eatStart = time.Time{}
		return
	}
	if time.Since(s.input.eatStart) < cons.ConsumeDuration() {
		return
	}
	s.input.eatStart = time.Time{}
	c.UseItem() // the "finished" signal: Dragonfly consumes the item
	c.ReleaseItem()
	// Vanilla tells the client it finished (ServerPlayer.completeUsingItem); without it the client
	// keeps eating: particles forever, and no new use_item while the key is held.
	w := s.packet()
	w.Int32(selfEntityID)
	w.Byte(9) // EntityEvent.USE_ITEM_COMPLETE
	s.queue(v778.ClientboundPlayEntityEvent, w)
}

// continueBreaking is called every tick while the client holds the break key.
func (s *Session) continueBreaking(c session.Controllable) {
	if s.input.breaking {
		c.ContinueBreaking(s.input.breakFace)
	}
}

// entityByID finds an entity the client knows by its Java id.
func (s *Session) entityByID(tx *world.Tx, id int32) (world.Entity, bool) {
	s.entMu.Lock()
	var h *world.EntityHandle
	for eh, eid := range s.entityIDs {
		if eid == id {
			h = eh
			break
		}
	}
	s.entMu.Unlock()
	if h == nil {
		return nil, false
	}
	return h.Entity(tx)
}

// releaseUseItem handles RELEASE_USE_ITEM. A Bedrock client finishes charging a crossbow with a
// second UseItem, which is when Dragonfly loads it (item.Chargeable has no Release); a Java client
// only lets go of the use key. Without the second UseItem the crossbow was never loaded, so the
// next use_item started a new charge instead of shooting.
func (s *Session) releaseUseItem(c session.Controllable) {
	held, _ := c.HeldItems()
	if _, ok := held.Item().(item.Chargeable); ok && c.UsingItem() {
		c.UseItem()
		return
	}
	c.ReleaseItem()
}
