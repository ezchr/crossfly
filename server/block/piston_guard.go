//go:build crossfly_full

package block

import (
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

// PistonGuard, if set, is asked before the piston at piston moves blocks: push are the blocks it moves one block
// towards dir, destroy the blocks it breaks. Returning false stops the move, as a block that cannot move would.
var PistonGuard func(tx *world.Tx, piston cube.Pos, push, destroy []cube.Pos, dir cube.Face) bool

// PistonMoving, if set, is called when the piston at piston starts moving blocks, before any of them changes.
var PistonMoving func(tx *world.Tx, piston cube.Pos, push, destroy []cube.Pos, dir cube.Face)

func pistonAllowed(tx *world.Tx, piston cube.Pos, push, destroy []cube.Pos, dir cube.Face) bool {
	return PistonGuard == nil || PistonGuard(tx, piston, push, destroy, dir)
}

func pistonMoving(tx *world.Tx, piston cube.Pos, push, destroy []cube.Pos, dir cube.Face) {
	if PistonMoving != nil {
		PistonMoving(tx, piston, push, destroy, dir)
	}
}
