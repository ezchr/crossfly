package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// TestMovementFromPreviousWorld verifies that movement read between a move to another world and the tick that tells
// the client about it does not take the player back to where it was in the world it left.
func TestMovementFromPreviousWorld(t *testing.T) {
	old, w := world.Config{Synchronous: true}.New(), world.Config{Synchronous: true}.New()
	defer old.Close()
	defer w.Close()

	s := newTestSession()
	c := &movingControllable{}
	c.pos = mgl64.Vec3{8.5, 4, 8.5}
	move := func(tx *world.Tx, pos mgl32.Vec3) {
		if err := (PlayerAuthInputHandler{}).handleMovement(&packet.PlayerAuthInput{Position: pos.Add(mgl32.Vec3{0, 1.62})}, s, tx, c); err != nil {
			t.Error(err)
		}
	}
	err := w.Do(func(tx *world.Tx) {
		s.chunkLoader = world.NewLoader(0, old, world.NopViewer{})
		move(tx, mgl32.Vec3{120, -59, 20})
		if want := (mgl64.Vec3{8.5, 4, 8.5}); c.pos != want {
			t.Errorf("moved to %v by the previous world's movement, want %v", c.pos, want)
		}
		s.chunkLoader = world.NewLoader(0, w, world.NopViewer{})
		move(tx, mgl32.Vec3{9, 4, 8.5})
		if c.pos[0] < 8.9 {
			t.Errorf("movement in the new world was ignored: at %v", c.pos)
		}
	}).Err()
	if err != nil {
		t.Fatal(err)
	}
}

// movingControllable is a positionedControllable that can be moved.
type movingControllable struct{ positionedControllable }

func (c *movingControllable) Rotation() cube.Rotation { return cube.Rotation{} }
func (c *movingControllable) RidingEntity(*world.Tx) (entity.Rideable, bool) {
	return nil, false
}
func (c *movingControllable) Move(delta mgl64.Vec3, _, _ float64) { c.pos = c.pos.Add(delta) }
