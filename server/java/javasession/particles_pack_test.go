package javasession

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world/particle"
	"github.com/ezchr/delta/bedrockpack/particles"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/go-gl/mathgl/mgl64"
)

// TestPackParticles: an effect of a converted pack, shown by its Bedrock name alone, is the Java
// particle the converter chose; one that goes on does so by itself.
func TestPackParticles(t *testing.T) {
	old := packEffects.Load()
	defer packEffects.Store(old)
	RegisterParticles(particles.Set{
		"test:puff": {ID: "test:puff", Particle: particles.Particle{Java: "dust", Colour: 0xff102030}, Size: 2, Burst: 1},
		"test:fade": {ID: "test:fade", Particle: particles.Particle{Java: "dust_color_transition", Colour: 0xff102030, Colour2: 0xff405060}, Size: 1, Burst: 3, Spread: [3]float64{1, 1, 1}},
		"test:on":   {ID: "test:on", Particle: particles.Particle{Java: "flame"}, Rate: 1, Active: 5},
	})
	s := fxTestSession()
	at := mgl64.Vec3{1.5, 70, 2.5}
	count := func() int {
		out := s.take()
		for _, p := range out {
			if p.id != v778.ClientboundPlayLevelParticles {
				t.Fatalf("packet %#x", p.id)
			}
		}
		return len(out)
	}
	for id, want := range map[string]int{"test:puff": 1, "test:fade": 1, "test:on": 0, "test:none": 0, "minecraft:heart_particle": 0} {
		s.ViewParticle(at, particle.Named{Bedrock: id})
		if n := count(); n != want {
			t.Errorf("%s: %d packets, want %d", id, n, want)
		}
	}
	for range 20 {
		s.tickEffects()
	}
	if n := count(); n != 5 {
		t.Errorf("going on: %d packets, want 5", n)
	}
}
