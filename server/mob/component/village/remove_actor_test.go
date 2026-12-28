//go:build crossfly_full

package village

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

// A villager that dies leaves its village while other claims are still counted: removeActor used to
// recompute the bounds with the dead villager still in order and no claims behind it, and panicked.
func TestRemoveActorWithClaim(t *testing.T) {
	a, b := &world.EntityHandle{}, &world.EntityHandle{}
	bedA := &POI{Pos: cube.Pos{0, 64, 0}, Type: POIBed, Owners: 1}
	bedB := &POI{Pos: cube.Pos{100, 64, 0}, Type: POIBed, Owners: 1}
	v := &Village{
		claimed:    map[*world.EntityHandle]*[poiTypes]*POI{a: {POIBed: bedA}, b: {POIBed: bedB}},
		order:      []*world.EntityHandle{a, b},
		workStamps: map[*world.EntityHandle]int64{a: 1},
	}
	v.removeActor(a)
	if len(v.order) != 1 || v.order[0] != b || v.claimed[a] != nil || len(v.workStamps) != 0 {
		t.Fatalf("the dead villager is still in the village: order %d", len(v.order))
	}
	if bedA.Owners != 0 || len(v.unclaimed[POIBed]) != 1 {
		t.Fatal("its bed is not free again")
	}
	if !v.bounds.Vec3Within(bedB.Pos.Vec3Centre()) || v.bounds.Vec3Within(bedA.Pos.Vec3Centre()) {
		t.Fatalf("bounds %v do not follow the claims that are left", v.bounds)
	}
	v.removeActor(b) // the last one: nothing left to count
	if len(v.claimedPOIs()) != 0 {
		t.Fatal("claims left")
	}
}
