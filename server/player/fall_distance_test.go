package player

import (
	"context"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/entity/effect"
	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/google/uuid"
)

// clientMoved is a session that is not session.Nop, so the player counts as moved by a client.
type clientMoved struct{ Session }

// fallWorld runs f with a survival player at (0.5, y, 0.5) over a stone floor whose top is at 64
// (x and z from -3 to 3). setup may place more blocks first.
func fallWorld(t *testing.T, y float64, setup func(tx *world.Tx), f func(tx *world.Tx, p *Player)) {
	t.Helper()
	w := world.Config{Synchronous: true, Entities: entity.DefaultRegistry}.New()
	t.Cleanup(func() { _ = w.Close() })
	_, _ = world.Call(context.Background(), w, func(tx *world.Tx) (struct{}, error) {
		for x := -3; x <= 3; x++ {
			for z := -3; z <= 3; z++ {
				tx.SetBlock(cube.Pos{x, 63, z}, block.Stone{}, nil)
			}
		}
		if setup != nil {
			setup(tx)
		}
		pos := mgl64.Vec3{0.5, y, 0.5}
		p := tx.AddEntity(world.EntitySpawnOpts{Position: pos}.New(Type, Config{
			Name: "Faller", UUID: uuid.New(), GameMode: world.GameModeSurvival, Health: 20, MaxHealth: 20, Position: pos,
		})).(*Player)
		p.s = clientMoved{Session: session.Nop} // moved by its client, as a connected player is
		defer func() { p.s = nil }()
		f(tx, p)
		return struct{}{}, nil
	})
}

// moveY moves p by dy (and a little sideways, so the move is never empty unless dy and side are 0).
func moveY(p *Player, dy, side float64) { p.Move(mgl64.Vec3{side, dy, 0}, 0, 0) }

// fallTo moves p down in steps of at most step until its feet are at floor, calling every(i) each move.
func fallTo(p *Player, floor, step float64, every func(i int)) {
	for i := 0; p.Position()[1] > floor; i++ {
		dy := -min(step, p.Position()[1]-floor)
		moveY(p, dy, 0.001)
		if every != nil {
			every(i)
		}
	}
	moveY(p, 0, 0.001) // a move on the ground
}

func wantHealth(t *testing.T, name string, p *Player, want float64) {
	t.Helper()
	if got := p.Health(); got != want {
		t.Errorf("%s: health %v, want %v", name, got, want)
	}
}

func TestFallDamagePlain(t *testing.T) {
	fallWorld(t, 74, nil, func(_ *world.Tx, p *Player) {
		fallTo(p, 64, 0.5, nil)
		wantHealth(t, "10 block fall", p, 13) // ceil(10-3)
	})
}

// TestFallNoFallByTinyUpwardMoves: a client nudging up a hair every few ticks of a fall used to
// reset the fall distance in the air and take no damage.
func TestFallNoFallByTinyUpwardMoves(t *testing.T) {
	fallWorld(t, 74, nil, func(_ *world.Tx, p *Player) {
		fallTo(p, 64, 0.5, func(i int) {
			if i%3 == 0 && p.Position()[1] > 64.5 {
				moveY(p, 0.001, 0.001)
			}
		})
		if p.Health() > 14 {
			t.Fatalf("no-fall by tiny upward moves: health %v, want damage", p.Health())
		}
	})
}

// TestFallNoFallByStillMoves: a still move in the air used to count as landing.
func TestFallNoFallByStillMoves(t *testing.T) {
	fallWorld(t, 74, nil, func(_ *world.Tx, p *Player) {
		fallTo(p, 64, 0.5, func(i int) {
			if i%3 == 0 {
				p.Move(mgl64.Vec3{}, 0, 0)
			}
		})
		wantHealth(t, "still moves in the fall", p, 13)
	})
}

func TestFallJumpsAndStairsNoDamage(t *testing.T) {
	fallWorld(t, 64, func(tx *world.Tx) {
		// Stairs going down from 70 to 64 along +x.
		for i := 0; i < 6; i++ {
			for y := 63; y < 63+6-i; y++ {
				tx.SetBlock(cube.Pos{4 + i, y, 0}, block.Stone{}, nil)
			}
		}
	}, func(_ *world.Tx, p *Player) {
		for j := 0; j < 5; j++ { // jumps on flat ground
			v, y := 0.42, 0.0
			for y+v > 0 || v > 0 {
				moveY(p, v, 0.01)
				y += v
				v = (v - 0.08) * 0.98
			}
			moveY(p, -y, 0.01)
		}
		wantHealth(t, "jumps", p, 20)
		p.Teleport(mgl64.Vec3{4.5, 69, 0.5})
		for i := 1; i < 6; i++ { // walk off each step: a 1 block drop
			p.Move(mgl64.Vec3{1, 0, 0}, 0, 0)
			moveY(p, -1, 0)
		}
		wantHealth(t, "stairs", p, 20)
	})
}

func TestFallIntoWater(t *testing.T) {
	fallWorld(t, 80, func(tx *world.Tx) {
		for y := 64; y < 67; y++ {
			tx.SetBlock(cube.Pos{0, y, 0}, block.Water{Still: true, Depth: 8}, nil)
		}
	}, func(_ *world.Tx, p *Player) {
		fallTo(p, 64, 0.5, nil)
		wantHealth(t, "into water", p, 20)
	})
}

func TestFallDownLadder(t *testing.T) {
	fallWorld(t, 74, func(tx *world.Tx) {
		for y := 64; y < 75; y++ {
			tx.SetBlock(cube.Pos{1, y, 0}, block.Stone{}, nil)
			tx.SetBlock(cube.Pos{0, y, 0}, block.Ladder{Facing: cube.West}, nil)
		}
	}, func(_ *world.Tx, p *Player) {
		fallTo(p, 64, 0.15, nil)
		wantHealth(t, "down a ladder", p, 20)
	})
}

func TestFallSoftLandings(t *testing.T) {
	for _, c := range []struct {
		name string
		b    world.Block
		top  float64
		want float64
	}{
		{"slime", block.Slime{}, 65, 20},
		{"hay", block.HayBale{}, 65, 20},                                // 20% of a 10 block fall: 2, under 3
		{"bed", block.Bed{Head: true, Facing: cube.North}, 64.5625, 18}, // half of 10: ceil(5-3)
	} {
		fallWorld(t, c.top+10, func(tx *world.Tx) { tx.SetBlock(cube.Pos{0, 64, 0}, c.b, nil) }, func(_ *world.Tx, p *Player) {
			fallTo(p, c.top, 0.5, nil)
			// Then bounce back up (slime, bed) and land again: the bounce must not add a fall.
			for i := 0; i < 4; i++ {
				moveY(p, 0.3, 0.001)
			}
			moveY(p, -1.2, 0.001)
			wantHealth(t, c.name, p, c.want)
		})
	}
}

// TestFallKnockbackUpDuringFall: an upward knock in the middle of a fall does not cancel it (vanilla).
func TestFallKnockbackUpDuringFall(t *testing.T) {
	fallWorld(t, 74, nil, func(_ *world.Tx, p *Player) {
		for p.Position()[1] > 69 {
			moveY(p, -0.5, 0.001)
		}
		moveY(p, 0.4, 0.001)
		moveY(p, 0.2, 0.001)
		fallTo(p, 64, 0.5, nil)
		wantHealth(t, "knocked up mid-fall", p, 12) // descent 5 + 5.6: ceil(10.6-3) = 8
	})
}

func TestFallSlowFallingNoDamage(t *testing.T) {
	fallWorld(t, 74, nil, func(_ *world.Tx, p *Player) {
		p.AddEffect(effect.New(effect.SlowFalling, 1, time.Minute))
		fallTo(p, 64, 0.5, nil)
		wantHealth(t, "slow falling", p, 20)
	})
}
