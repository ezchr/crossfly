package player

import (
	"time"

	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// MaxRewind is the furthest back a hit is judged: a player's hit is checked against where the
// target was this long ago at most, whatever the player's ping.
const MaxRewind = 200 * time.Millisecond

// RewindLatencySource may be implemented by a player's Handler to give the round trip the server
// measured to the player's client, when it knows better than the connection does (a player who
// joined through a relay, whose connection here only covers the relay's hop). ok false falls back
// to the connection's own measurement. It must not block, and never trusts a value the client
// reports about itself.
type RewindLatencySource interface {
	RewindLatency(p *Player) (rtt time.Duration, ok bool)
}

// Rewind returns how far back in time p's hits are judged: p's network round trip as the server
// measured it, at most MaxRewind. A player sees others where they were one round trip ago (their
// moves take half of it to reach p, and p's hit half to come back), so that is where p aimed.
func (p *Player) Rewind() time.Duration {
	rtt, ok := time.Duration(0), false
	if src, has := p.Handler().(RewindLatencySource); has {
		rtt, ok = src.RewindLatency(p)
	}
	if !ok {
		switch c := p.conn(); {
		case c == session.Nop:
			rtt = 0
		case p.session() != session.Nop:
			// Bedrock: RakNet reports half the round trip.
			rtt = 2 * c.Latency()
		default:
			// Java: the keep-alive round trip.
			rtt = c.Latency()
		}
	}
	return min(max(rtt, 0), MaxRewind)
}

// LagCompensatedPosition returns where e was when p saw it: its position Rewind ago,
// interpolated between the positions the world records every tick. With no lag it is e's
// current position.
func (p *Player) LagCompensatedPosition(e world.Entity) mgl64.Vec3 {
	return rewoundPosition(e, p.Rewind(), time.Now())
}

// rewoundPosition returns e's position rewind before now.
func rewoundPosition(e world.Entity, rewind time.Duration, now time.Time) mgl64.Vec3 {
	if rewind <= 0 {
		return e.Position()
	}
	return e.H().PositionAt(now.Add(-min(rewind, MaxRewind)), now)
}

// canReachEntity reports whether p can reach e where it is now or where p saw it (see
// LagCompensatedPosition).
func (p *Player) canReachEntity(e world.Entity) bool {
	if p.canReach(e.Position()) {
		return true
	}
	return p.Rewind() > 0 && p.canReach(p.LagCompensatedPosition(e))
}
