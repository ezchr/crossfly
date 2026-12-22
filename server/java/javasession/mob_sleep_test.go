package javasession

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

type sleepyMob struct {
	world.Entity
	bed    cube.Pos
	asleep bool
}

func (m sleepyMob) SleepingBed() (cube.Pos, bool) { return m.bed, m.asleep }

// A sleeping villager is put in the middle of its bed's head, where the client lays it down from; one
// that is up is where it is.
func TestSleepingMobPosition(t *testing.T) {
	at := mgl64.Vec3{4.5, 65, 2.9}
	m := sleepyMob{bed: cube.Pos{4, 64, 2}, asleep: true}
	if got := sleeperPos(m, at); got != (mgl64.Vec3{4.5, 64.6875, 2.5}) {
		t.Errorf("asleep at %v", got)
	}
	if pos, sleeping, ok := sleepingIn(m); !ok || !sleeping || pos != m.bed {
		t.Errorf("sleeping in %v %v %v", pos, sleeping, ok)
	}
	m.asleep = false
	if got := sleeperPos(m, at); got != at {
		t.Errorf("awake at %v", got)
	}
	if _, sleeping, ok := sleepingIn(m); !ok || sleeping {
		t.Error("awake: the client must be told it left the bed")
	}
}
