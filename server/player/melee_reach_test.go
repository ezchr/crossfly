package player

import (
	"math"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// A target just out of reach is refused, unless ExtendMeleeReach accepts it.
func TestExtendMeleeReach(t *testing.T) {
	out := 0.5 + math.Sqrt(64-1.62*1.62) + 0.5
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		target := addTarget(tx, mgl64.Vec3{0.5, 0, out})
		if p.AttackEntity(target) {
			t.Fatal("a target out of reach was hit with no hook")
		}
	})
	asked := 0
	ExtendMeleeReach = func(*Player, world.Entity) bool { asked++; return true }
	defer func() { ExtendMeleeReach = nil }()
	spearWorld(t, world.GameModeSurvival, func(tx *world.Tx, p *Player) {
		target := addTarget(tx, mgl64.Vec3{0.5, 0, out})
		if !p.AttackEntity(target) || asked != 1 {
			t.Fatalf("hook accepting: hit refused or hook asked %d times", asked)
		}
	})
}
