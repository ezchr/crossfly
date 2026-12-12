//go:build crossfly_full

package mobtest_test

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/mob"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/world"
)

// The frostbite of Bedrock 1.26.70 runs from its definition (frostbite.json) and its ranged attack fires
// the minecraft:ice_ball projectile of ice_ball.json, which flies and is removed when it hits.
func TestFrostbiteIceBall(t *testing.T) {
	needs(t, true, false)
	w, fb, p := projectileArena(t, "minecraft:frostbite")
	ok := false
	fb.With(func(m *mob.Mob) { ok = m.Identifier() == "minecraft:frostbite" })
	if !ok {
		t.Fatal("no frostbite spawned")
	}
	shoot(t, w, fb, p, "minecraft:ice_ball")
	if n := projectiles(w, "minecraft:ice_ball"); n != 1 {
		t.Fatalf("%d ice balls in the world, want 1", n)
	}
	if _, ok := w.TickUntil(60, func(*world.Tx) bool { return projectiles(w, "minecraft:ice_ball") == 0 }); !ok {
		t.Fatal("the ice ball never hit anything")
	}
}

// A player throws the ice ball item as the minecraft:ice_ball projectile (minecraft:throwable).
func TestIceBallItemThrow(t *testing.T) {
	needs(t, true, false)
	w, _, p := projectileArena(t, "minecraft:frostbite")
	thrown := false
	p.With(func(pl *player.Player) {
		thrown = item.ThrowDefinedProjectile != nil && item.ThrowDefinedProjectile(pl.Tx(), pl, "minecraft:ice_ball")
	})
	if !thrown {
		t.Fatal("the ice ball was not thrown")
	}
	if n := projectiles(w, "minecraft:ice_ball"); n != 1 {
		t.Fatalf("%d ice balls in the world, want 1", n)
	}
}
