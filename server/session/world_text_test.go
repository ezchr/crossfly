package session

import (
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// TestTextEntityIsShape: a text entity reaches the client as a text shape only, never as an entity.
func TestTextEntityIsShape(t *testing.T) {
	w := world.Config{Log: slog.New(slog.DiscardHandler), Synchronous: true}.New()
	defer w.Close()
	s := newTestSession()
	next := func(what string) protocol.PrimitiveShape {
		t.Helper()
		if len(s.packets) != 1 {
			t.Fatalf("%s: %d packets, want 1", what, len(s.packets))
		}
		pk, ok := (<-s.packets).(*packet.PrimitiveShapes)
		if !ok || len(pk.Shapes) != 1 {
			t.Fatalf("%s: not one shape: %#v", what, pk)
		}
		return pk.Shapes[0]
	}
	text := func(what, want string, y float32) uint64 {
		t.Helper()
		sh := next(what)
		data, ok := sh.ExtraShapeData.(*protocol.TextShape)
		pos, _ := sh.Location.Value()
		if !ok || data.Text != want || pos[1] != y {
			t.Fatalf("%s: %#v at %v, want %q at y %v", what, sh.ExtraShapeData, pos, want, y)
		}
		return sh.NetworkID
	}
	w.Do(func(tx *world.Tx) {
		e := tx.AddEntity(entity.NewText("Shop", mgl64.Vec3{1, 10, 2})).(*entity.Ent)
		s.ViewEntity(e)
		id := text("view", "Shop", 10.5)
		s.ViewEntityVelocity(e, mgl64.Vec3{1})
		s.ViewEntityMovement(e, mgl64.Vec3{1, 11, 2}, cube.Rotation{}, false)
		if text("move", "Shop", 11.5) != id {
			t.Fatal("moving changed the shape's ID")
		}
		e.SetNameTag("Closed")
		s.ViewEntityState(e)
		text("state", "Closed", 10.5)

		mob := tx.AddEntity(entity.NewText("", mgl64.Vec3{5, 10, 5}))
		bar := tx.AddEntity(entity.NewAttachedText("Bar", mgl64.Vec3{5, 12, 5}, mob)).(*entity.Ent)
		s.ViewEntity(bar)
		text("attached to something the client does not have", "Bar", 12.5)
		s.entityRuntimeIDs[mob.H()] = 77
		s.ViewEntityTeleport(bar, mgl64.Vec3{8, 12, 5})
		sh := next("attached")
		if on, _ := sh.AttachedToEntityID.Value(); on != 77 {
			t.Fatalf("attached to %v, want 77", on)
		} else if at, _ := sh.Location.Value(); at != (mgl32.Vec3{0, 2.5, 0}) {
			t.Fatalf("offset %v, want 2.5 up", at)
		}
		s.HideEntity(e)
		if sh := next("hide"); sh.NetworkID != id {
			t.Fatal("hid another shape")
		} else if _, ok := sh.Type.Value(); ok {
			t.Fatal("hide has a type: the client would keep it")
		}
	})
}
