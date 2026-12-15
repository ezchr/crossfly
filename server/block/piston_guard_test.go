//go:build crossfly_full

package block

import (
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

// guardPistons sets PistonGuard to refuse moving the block at locked and records what PistonMoving reports.
func guardPistons(t *testing.T, locked cube.Pos) *[]cube.Pos {
	t.Helper()
	var moved []cube.Pos
	PistonGuard = func(_ *world.Tx, _ cube.Pos, push, destroy []cube.Pos, _ cube.Face) bool {
		return !slices.Contains(push, locked) && !slices.Contains(destroy, locked)
	}
	PistonMoving = func(_ *world.Tx, _ cube.Pos, push, _ []cube.Pos, _ cube.Face) { moved = append(moved, push...) }
	t.Cleanup(func() { PistonGuard, PistonMoving = nil, nil })
	return &moved
}

func TestPistonGuardJava(t *testing.T) {
	for _, lock := range []bool{false, true} {
		locked := cube.Pos{9, 9, 9}
		if lock {
			locked = cube.Pos{2, 64, 0}
		}
		moved := guardPistons(t, locked)
		w := world.Config{Dim: world.End, Synchronous: true}.New()
		pos := cube.Pos{0, 64, 0}
		runWorld(w, func(tx *world.Tx) {
			tx.SetBlock(cube.Pos{1, 64, 0}, Stone{}, nil)
			tx.SetBlock(cube.Pos{2, 64, 0}, Stone{}, nil)
			tx.SetBlock(pos, Piston{Facing: cube.FaceEast}, nil)
			tx.SetBlock(pos.Side(cube.FaceWest), RedstoneBlock{}, nil)
		})
		for range 4 {
			w.AdvanceTick()
		}
		runWorld(w, func(tx *world.Tx) {
			_, pushed := tx.Block(cube.Pos{3, 64, 0}).(Stone)
			if pushed == lock {
				t.Errorf("locked=%t: stone pushed %t", lock, pushed)
			}
			if lock != (len(*moved) == 0) {
				t.Errorf("locked=%t: PistonMoving reported %v", lock, *moved)
			}
		})
		_ = w.Close()
	}
}

func TestPistonGuardDragonfly(t *testing.T) {
	for _, lock := range []bool{false, true} {
		locked := cube.Pos{9, 9, 9}
		if lock {
			locked = cube.Pos{2, 64, 0}
		}
		moved := guardPistons(t, locked)
		w := dfpWorld(t)
		pos := cube.Pos{0, 64, 0}
		runWorld(w, func(tx *world.Tx) {
			tx.SetBlock(cube.Pos{1, 64, 0}, Stone{}, nil)
			tx.SetBlock(cube.Pos{2, 64, 0}, Stone{}, nil)
			tx.SetBlock(pos, Piston{Facing: cube.FaceEast}, nil)
		})
		dfpTicks(w, 2)
		runWorld(w, func(tx *world.Tx) { tx.SetBlock(pos.Side(cube.FaceWest), RedstoneBlock{}, nil) })
		dfpTicks(w, 6)
		_, pushed := dfpBlockAt[Stone](t, w, cube.Pos{3, 64, 0})
		if pushed == lock {
			t.Errorf("locked=%t: stone pushed %t", lock, pushed)
		}
		if lock != (len(*moved) == 0) {
			t.Errorf("locked=%t: PistonMoving reported %v", lock, *moved)
		}
	}
}
