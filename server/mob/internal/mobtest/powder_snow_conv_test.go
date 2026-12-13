//go:build crossfly_full

package mobtest_test

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/mob"
	"github.com/df-mc/dragonfly/server/mob/internal/mobtest"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// powderSnowConversion spawns id in a powder snow pit and returns the ticks until it shook and until an
// entity of type into appeared.
func powderSnowConversion(t *testing.T, id, into string) (shook, n int) {
	t.Helper()
	w := mobtest.New(t, mobtest.Options{})
	w.Do(func(tx *world.Tx) {
		w.Floor(tx, 0, 4, block.Stone{})
		for x := -1; x <= 1; x++ {
			for z := -1; z <= 1; z++ {
				for y := 1; y <= 3; y++ {
					tx.SetBlock(cube.Pos{x, y, z}, block.PowderSnow{}, nil)
				}
			}
		}
		w.Wall(tx, cube.Pos{-2, 1, -2}, cube.Pos{2, 1, -2}, 4, block.Stone{})
		w.Wall(tx, cube.Pos{-2, 1, 2}, cube.Pos{2, 1, 2}, 4, block.Stone{})
		w.Wall(tx, cube.Pos{-2, 1, -2}, cube.Pos{-2, 1, 2}, 4, block.Stone{})
		w.Wall(tx, cube.Pos{2, 1, -2}, cube.Pos{2, 1, 2}, 4, block.Stone{})
	})
	z := w.Spawn(id, mgl64.Vec3{0.5, 1, 0.5}, mob.SpawnOptions{Event: "minecraft:as_adult"})
	shook = -1
	n, ok := w.TickUntil(700, func(tx *world.Tx) bool {
		if m, ok := z.Mob(tx); ok {
			if shook < 0 && m.Shaking() {
				shook = w.Ticks()
			}
			if m.FreezeTicks() > 0 {
				t.Errorf("%s froze in powder snow (freezing_immune since 1.26.70)", id)
			}
		}
		for e := range tx.Entities() {
			if e.H().Type().EncodeEntity() == into {
				return true
			}
		}
		return false
	})
	if !ok {
		t.Fatalf("%s did not become %s in %d ticks (shaking at %d):\n%v", id, into, n, shook, w.Dump(z))
	}
	t.Logf("%s: shaking at %d, %s at %d", id, shook, into, n)
	return shook, n
}

// TestZombieFreezesIntoFrostbite: Bedrock 1.26.70 zombie.json: in powder snow without leather armour the
// zombie starts its frostbite transformation (7 s timer), shakes (15 s delay) and becomes a frostbite.
func TestZombieFreezesIntoFrostbite(t *testing.T) {
	needs(t, true, true, "minecraft:environment_sensor", "minecraft:timer", "minecraft:transformation")
	long(t)
	shook, n := powderSnowConversion(t, "minecraft:zombie", "minecraft:frostbite")
	if shook < 130 || shook > 160 {
		t.Errorf("shaking started at tick %d, want about 140 (7 s timer)", shook)
	}
	if d := n - shook; d < 290 || d > 320 {
		t.Errorf("converted %d ticks after shaking started, want 300 (15 s delay)", d)
	}
}

// TestHuskFreezesIntoZombie: husks (and drowned) first become zombies in powder snow.
func TestHuskFreezesIntoZombie(t *testing.T) {
	needs(t, true, true, "minecraft:environment_sensor", "minecraft:timer", "minecraft:transformation")
	long(t)
	powderSnowConversion(t, "minecraft:husk", "minecraft:zombie")
}
