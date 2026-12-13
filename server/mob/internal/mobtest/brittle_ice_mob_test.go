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

// brittleIceUnder spawns id on a single brittle ice block over a pit and ticks; it returns the block under
// the mob's spawn afterwards.
func brittleIceUnder(t *testing.T, id string, ticks int) world.Block {
	t.Helper()
	w := mobtest.New(t, mobtest.Options{})
	at := cube.Pos{0, 3, 0}
	w.Do(func(tx *world.Tx) {
		w.Floor(tx, 0, 4, block.Stone{})
		w.Wall(tx, cube.Pos{-1, 1, -1}, cube.Pos{1, 1, -1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{-1, 1, 1}, cube.Pos{1, 1, 1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{-1, 1, -1}, cube.Pos{-1, 1, 1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{1, 1, -1}, cube.Pos{1, 1, 1}, 3, block.Stone{})
		tx.SetBlock(at, block.BrittleIce{}, nil)
	})
	w.Spawn(id, mgl64.Vec3{0.5, 4, 0.5}, mob.SpawnOptions{Event: "minecraft:as_adult"})
	w.TickUntil(ticks, func(*world.Tx) bool { return false })
	var b world.Block
	w.Do(func(tx *world.Tx) { b = tx.Block(at) })
	return b
}

// TestBrittleIceBreaksUnderZombie: a living mob cracks brittle ice once every 24 ticks; after three cracks
// it breaks into air.
func TestBrittleIceBreaksUnderZombie(t *testing.T) {
	needs(t, true, false)
	if b := brittleIceUnder(t, "minecraft:zombie", 130); b != (block.Air{}) {
		t.Fatalf("brittle ice under a zombie is %#v after 130 ticks, want air", b)
	}
}

// TestBrittleIceHoldsStray: minecraft:can_stand_on_brittle_ice (strays, frostbites) does not crack it.
func TestBrittleIceHoldsStray(t *testing.T) {
	needs(t, true, false)
	if b := brittleIceUnder(t, "minecraft:stray", 130); b != (block.BrittleIce{}) {
		t.Fatalf("brittle ice under a stray is %#v, want uncracked", b)
	}
}

// TestPigFreezesInPowderSnow: a mob without freezing immunity freezes in powder snow and takes freezing
// damage once fully frozen.
func TestPigFreezesInPowderSnow(t *testing.T) {
	needs(t, true, false)
	w := mobtest.New(t, mobtest.Options{})
	w.Do(func(tx *world.Tx) {
		w.Floor(tx, 0, 4, block.Stone{})
		tx.SetBlock(cube.Pos{0, 1, 0}, block.PowderSnow{}, nil)
		tx.SetBlock(cube.Pos{0, 2, 0}, block.PowderSnow{}, nil)
		w.Wall(tx, cube.Pos{-1, 1, -1}, cube.Pos{1, 1, -1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{-1, 1, 1}, cube.Pos{1, 1, 1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{-1, 1, -1}, cube.Pos{-1, 1, 1}, 3, block.Stone{})
		w.Wall(tx, cube.Pos{1, 1, -1}, cube.Pos{1, 1, 1}, 3, block.Stone{})
	})
	p := w.Spawn("minecraft:pig", mgl64.Vec3{0.5, 1, 0.5}, mob.SpawnOptions{})
	var start float64
	p.With(func(m *mob.Mob) { start = m.Health() })
	w.TickUntil(230, func(*world.Tx) bool { return false })
	p.With(func(m *mob.Mob) {
		if m.FreezeTicks() != 140 {
			t.Errorf("freeze ticks %d after 230 ticks in powder snow, want 140", m.FreezeTicks())
		}
		if m.Health() >= start {
			t.Errorf("health %v, want freezing damage below %v", m.Health(), start)
		}
	})
}
