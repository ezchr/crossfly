package javasession

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	v778 "github.com/ezchr/go-mcjava/v778"
)

// A mob seen before its first tick (one loaded from disk) has scale 1 until its component groups
// set its own: its model is drawn again at the new scale, not left at the first one.
func TestEntityModelFollowsScale(t *testing.T) {
	const name = "test:scaled_model"
	m := &EntityModel{Parts: []ModelPart{{ItemModel: "test:part"}, {ItemModel: "test:part2"}}, Scale: 0.6}
	RegisterEntityModel(name, func(world.Entity) *EntityModel { return m })
	defer RegisterEntityModel(name, nil)

	s := mobTestSession()
	e := newFakeMob(name) // scale 1, as a loaded mob before its first tick
	s.entityIDs[e.H()] = 9
	s.viewModel(e, 9, e.pos, e.rot)
	if d := s.modelDrawn[9]; d.f < 1.66 || d.f > 1.67 {
		t.Fatalf("drawn at %v, want 1/0.6", d.f)
	}
	first := append([]int32(nil), s.modelParts[9]...)
	s.take()

	e.scale = 0.6 // its groups applied
	s.ViewEntityState(e)
	if d := s.modelDrawn[9]; d.f != 1 {
		t.Fatalf("after the scale change drawn at %v, want 1", d.f)
	}
	if len(s.modelParts[9]) != 2 || s.modelParts[9][0] == first[0] {
		t.Fatalf("parts %v not drawn again (were %v)", s.modelParts[9], first)
	}
	removed := false
	for _, p := range s.take() {
		if p.id == v778.ClientboundPlayRemoveEntities {
			removed = true
		}
	}
	if !removed {
		t.Fatal("old parts not removed")
	}

	// Nothing changed: nothing drawn again.
	again := s.modelParts[9][0]
	s.ViewEntityState(e)
	if s.modelParts[9][0] != again {
		t.Fatal("model drawn again without a change")
	}
}
