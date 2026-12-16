package player

import (
	"math"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// sprintSpeed is a sprinting player's ground speed in blocks a second.
const sprintSpeed = 5.612

// fixedRTT is a handler that reports a fixed round trip for lag compensation.
type fixedRTT struct {
	NopHandler
	rtt time.Duration
}

func (h fixedRTT) RewindLatency(*Player) (time.Duration, bool) { return h.rtt, true }

// sprintingTarget adds a target that has sprinted along +Z for the last second and is now at
// z = zNow, with its position recorded every tick as the world does.
func sprintingTarget(tx *world.Tx, zNow float64) *Player {
	target := addTarget(tx, mgl64.Vec3{0.5, 0, zNow})
	now := time.Now()
	for age := 1000 * time.Millisecond; age > 0; age -= 50 * time.Millisecond {
		target.H().RecordPosition(now.Add(-age), mgl64.Vec3{0.5, 0, zNow - sprintSpeed*age.Seconds()})
	}
	return target
}

// zSeenAt8 is the target's z at which the attacker's eyes (at y 1.62, z 0.5) are just under 8
// blocks from its feet: the edge of Dragonfly's reach.
var zSeenAt8 = 0.5 + math.Sqrt(64-1.62*1.62) - 0.05

func TestLagCompensationHitsWhereSeen(t *testing.T) {
	// The attacker (100 ms round trip) saw the target at the edge of reach; it has sprinted
	// 0.56 blocks further since.
	zNow := zSeenAt8 + sprintSpeed*0.1
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		p.Handle(fixedRTT{rtt: 100 * time.Millisecond})
		target := sprintingTarget(tx, zNow)
		if p.canReach(target.Position()) {
			t.Fatalf("target now at z %.2f should be out of reach without compensation", zNow)
		}
		if got := p.Rewind(); got != 100*time.Millisecond {
			t.Fatalf("rewind = %v, want 100ms", got)
		}
		seen := p.LagCompensatedPosition(target)
		if math.Abs(seen[2]-zSeenAt8) > 0.02 {
			t.Fatalf("compensated z = %.3f, want %.3f", seen[2], zSeenAt8)
		}
		if !p.AttackEntity(target) {
			t.Fatal("hit on the target where the attacker saw it was refused")
		}
	})
}

func TestLagCompensationCapped(t *testing.T) {
	// A claimed 1000 ms gets only 200 ms: the target was in reach 1 s ago, not 200 ms ago.
	zNow := zSeenAt8 + sprintSpeed*0.5
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		p.Handle(fixedRTT{rtt: time.Second})
		target := sprintingTarget(tx, zNow)
		if got := p.Rewind(); got != MaxRewind {
			t.Fatalf("rewind = %v, want the %v cap", got, MaxRewind)
		}
		seen := p.LagCompensatedPosition(target)
		if want := zNow - sprintSpeed*MaxRewind.Seconds(); math.Abs(seen[2]-want) > 0.02 {
			t.Fatalf("compensated z = %.3f, want %.3f (200 ms back)", seen[2], want)
		}
		if p.AttackEntity(target) {
			t.Fatal("a 1000 ms ping reached a target that was only in reach more than 200 ms ago")
		}
	})
}

func TestLagCompensationZeroPing(t *testing.T) {
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		// No session and no handler measurement: no rewind, exactly as before.
		target := sprintingTarget(tx, zSeenAt8+sprintSpeed*0.1)
		if got := p.Rewind(); got != 0 {
			t.Fatalf("rewind = %v, want 0", got)
		}
		if got := p.LagCompensatedPosition(target); got != target.Position() {
			t.Fatalf("compensated position %v, want the current %v", got, target.Position())
		}
		if p.AttackEntity(target) {
			t.Fatal("zero ping reached a target out of reach now")
		}
		near := addTarget(tx, mgl64.Vec3{0.5, 0, zSeenAt8})
		if !p.AttackEntity(near) {
			t.Fatal("zero ping could not hit a target in reach now")
		}
	})
	// A 0 ms measurement from the handler is the same.
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		p.Handle(fixedRTT{rtt: 0})
		target := sprintingTarget(tx, zSeenAt8+sprintSpeed*0.1)
		if p.Rewind() != 0 || p.LagCompensatedPosition(target) != target.Position() || p.AttackEntity(target) {
			t.Fatal("a 0 ms round trip changed the hit")
		}
	})
}
