//go:build crossfly_full

package entity_test

import (
	"context"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// Wooden doors, trapdoors and levers in reach toggle; iron doors do not.
func TestWindBurstToggles(t *testing.T) {
	w := windWorld(t)
	_, _ = world.Call(context.Background(), w, func(tx *world.Tx) (struct{}, error) {
		door := block.WoodDoor{Wood: block.OakWood(), Facing: cube.North}
		top := door
		top.Top = true
		tx.SetBlock(cube.Pos{1, 64, 0}, door, nil)
		tx.SetBlock(cube.Pos{1, 65, 0}, top, nil)
		iron := block.IronDoor{Facing: cube.North}
		ironTop := iron
		ironTop.Top = true
		tx.SetBlock(cube.Pos{-1, 64, 0}, iron, nil)
		tx.SetBlock(cube.Pos{-1, 65, 0}, ironTop, nil)
		tx.SetBlock(cube.Pos{0, 64, 1}, block.WoodTrapdoor{Wood: block.OakWood()}, nil)

		windBurst().Burst(tx, mgl64.Vec3{0.5, 64.5, 0.5})

		if d := tx.Block(cube.Pos{1, 64, 0}).(block.WoodDoor); !d.Open {
			t.Error("wooden door not opened")
		}
		if d := tx.Block(cube.Pos{1, 65, 0}).(block.WoodDoor); !d.Open {
			t.Error("top of the wooden door not opened with it")
		}
		if d := tx.Block(cube.Pos{-1, 64, 0}).(block.IronDoor); d.Open {
			t.Error("iron door opened")
		}
		if d := tx.Block(cube.Pos{0, 64, 1}).(block.WoodTrapdoor); !d.Open {
			t.Error("trapdoor not opened")
		}
		return struct{}{}, nil
	})
}
