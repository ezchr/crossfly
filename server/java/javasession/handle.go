package javasession

import (
	"errors"
	"math"
	"time"

	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// handle handles one packet from the client.
func (s *Session) handle(id int32, body []byte) error {
	r := wire.NewReader(body)
	switch id {
	case v778.ServerboundPlaySelectTrade:
		if i := r.VarInt(); r.Err == nil {
			s.MerchantSelect(int(i))
		}
	case v778.ServerboundPlayKeepAlive:
		s.keepAliveAnswered(body, time.Now()) // normally timed by readLoop's reader on arrival
	case v778.ServerboundPlayAcceptTeleportation:
		tp := r.VarInt()
		s.pendingTeleport.CompareAndSwap(tp, 0)
	case v778.ServerboundPlayMovePlayerPos:
		x, y, z := r.Float64(), r.Float64(), r.Float64()
		flags := r.Byte()
		if r.Err == nil {
			return s.move(&mgl64.Vec3{x, y, z}, nil, flags)
		}
	case v778.ServerboundPlayMovePlayerPosRot:
		x, y, z := r.Float64(), r.Float64(), r.Float64()
		yaw, pitch := r.Float32(), r.Float32()
		flags := r.Byte()
		if r.Err == nil {
			return s.move(&mgl64.Vec3{x, y, z}, &[2]float32{yaw, pitch}, flags)
		}
	case v778.ServerboundPlayMovePlayerRot:
		yaw, pitch := r.Float32(), r.Float32()
		flags := r.Byte()
		if r.Err == nil {
			return s.move(nil, &[2]float32{yaw, pitch}, flags)
		}
	case v778.ServerboundPlayMovePlayerStatusOnly:
		if flags := r.Byte(); r.Err == nil {
			s.moveStatus(flags)
		}
	case v778.ServerboundPlayChunkBatchReceived:
		rate := float64(r.Float32())
		if rate != rate || rate < 0.01 { // NaN or nonsense: vanilla clamps the same way
			rate = 0.01
		}
		s.chunkRate.Store(int64(min(rate, 64) * 1000))
		s.batchInFlight.Store(false)
	default:
		if ok, err := s.handleTextPacket(id, body); ok {
			return err
		}
		if ok, err := s.handleInventoryPacket(id, body); ok {
			return err
		}
		if ok, err := s.handleInput(id, body); ok {
			return err
		}
	}
	return r.Err
}

// errInvalidMove is returned for a move a vanilla client cannot send (NaN, infinite or far
// outside any world); the client is disconnected, like vanilla does.
var errInvalidMove = errors.New("invalid move")

// validMove reports whether a client position and rotation are finite and inside the limits
// vanilla accepts (ServerGamePacketListenerImpl.containsInvalidValues / clamps).
func validMove(pos *mgl64.Vec3, rot *[2]float32) bool {
	if pos != nil {
		for _, v := range pos {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return false
			}
		}
		if math.Abs(pos[0]) > 3e7 || math.Abs(pos[2]) > 3e7 || math.Abs(pos[1]) > 2e7 {
			return false
		}
	}
	if rot != nil {
		for _, v := range rot {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return false
			}
		}
	}
	return true
}

// move applies a client move. Positions are feet positions on both editions.
func (s *Session) move(pos *mgl64.Vec3, rot *[2]float32, flags byte) error {
	if !validMove(pos, rot) {
		return errInvalidMove
	}
	if rot != nil {
		rot[1] = max(-90, min(90, rot[1]))
	}
	rideMove := s.input.rideMove
	err := s.withPlayer(func(tx *world.Tx, c session.Controllable) {
		if rot != nil {
			// A rider steers with its look, which comes every tick in move packets; its keys
			// (player_input) come only when they change. As for a Bedrock rider, whose look comes
			// with its keys every tick, the vehicle gets the keys again with each new look.
			s.rideLook(tx, c, rideMove, rot[0], rot[1])
		}
		// Checked in the world transaction: a teleport made there after this packet was read
		// must not be undone by it.
		if s.pendingTeleport.Load() != 0 {
			// The client has not caught up with our last teleport yet: its position is stale, but
			// its look is not (a rider, which may never answer a teleport, keeps turning).
			if rot != nil {
				r := c.Rotation()
				c.Move(mgl64.Vec3{}, float64(rot[0])-r.Yaw(), float64(rot[1])-r.Pitch())
			}
			return
		}
		if tx.World() != s.loader.World() {
			return // moved to another world: the next tick's switchWorld teleports the client
		}
		var delta mgl64.Vec3
		clipped := false
		if pos != nil {
			// A border column is a wall the Java client does not know: the move stops at it.
			delta, clipped = borderClip(tx, c, pos.Sub(c.Position()))
		}
		var dyaw, dpitch float64
		if rot != nil {
			r := c.Rotation()
			dyaw, dpitch = float64(rot[0])-r.Yaw(), float64(rot[1])-r.Pitch()
		}
		c.Move(delta, dyaw, dpitch)
		s.landed(c, flags&moveFlagOnGround != 0)
		if clipped {
			s.snapBack(c)
		}
	})
	if err != nil && !stopped(err) {
		s.log.Debug("move", "err", err)
	}
	return nil
}

// keepAliveAnswered times a keep-alive answer that arrived at at. Only the keep-alive we are waiting
// for counts (ids are send times in nanoseconds). The whole round trip, smoothed like vanilla (3/4
// old, 1/4 new; the first measurement as it is). Safe to call from any goroutine.
func (s *Session) keepAliveAnswered(body []byte, at time.Time) {
	r := wire.NewReader(body)
	ka := r.Int64()
	if ka == 0 || !s.keepAlive.CompareAndSwap(ka, 0) {
		return
	}
	sent := ka
	if t := s.keepAliveSent.Load(); t > ka {
		sent = t // when it left the server, not when it was queued
	}
	rtt := int64(min(time.Duration(at.UnixNano()-sent), time.Minute))
	if old := s.latency.Load(); old != 0 {
		rtt = (old*3 + rtt) / 4
	}
	s.latency.Store(max(rtt, 1))
}

// rideLook gives the vehicle c steers the rider's keys move and look yaw, pitch.
func (s *Session) rideLook(tx *world.Tx, c session.Controllable, move mgl64.Vec2, yaw, pitch float32) {
	h := c.RidingEntityHandle()
	if h == nil {
		return
	}
	if e, ok := h.Entity(tx); ok {
		if rideable, ok := entity.RideableOf(e); ok {
			rideable.MoveInput(move, yaw, pitch)
		}
	}
}
