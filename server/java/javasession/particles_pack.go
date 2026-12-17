package javasession

import (
	"maps"
	"math"
	"sync"
	"sync/atomic"

	"github.com/ezchr/delta/bedrockpack/particles"
	"github.com/ezchr/go-mcjava/play"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/go-gl/mathgl/mgl64"
)

// Particle effects of Bedrock packs, drawn with the closest Java particles
// (github.com/ezchr/delta/bedrockpack/particles): those shown by name (particle.Named without a Java
// type) and those the animations of converted models start.

// effectRange is how far away effects are drawn: Java clients show particles up to 32 blocks away.
const effectRange = 32.0

var (
	packEffectsMu sync.Mutex
	packEffects   atomic.Pointer[particles.Set]
)

// RegisterParticles has Java players see the particle effects of a converted pack
// (javapack.Result.Particles). A later effect of the same name wins.
func RegisterParticles(set particles.Set) {
	packEffectsMu.Lock()
	defer packEffectsMu.Unlock()
	all := particles.Set{}
	if p := packEffects.Load(); p != nil {
		maps.Copy(all, *p)
	}
	maps.Copy(all, set)
	packEffects.Store(&all)
}

// effects are the particle effects that run for the player.
type effects struct {
	mu sync.Mutex
	particles.Emitters
}

// lockEffects gives the running effects the registered set. The caller unlocks s.running.mu.
func (s *Session) lockEffects() {
	s.running.mu.Lock()
	if p := packEffects.Load(); p != nil {
		s.running.Set = *p
	}
	if s.running.Show == nil {
		s.running.Show = s.showEffect
	}
}

// packEffect shows the effect id of a registered pack at pos. It does nothing for other names.
func (s *Session) packEffect(id string, pos mgl64.Vec3) {
	if p := packEffects.Load(); p == nil || (*p)[id] == nil {
		return
	}
	s.lockEffects()
	defer s.running.mu.Unlock()
	s.running.Start(id, nil, nil, false, 0, func() ([3]float64, bool) { return pos, true })
}

func (s *Session) showEffect(e *particles.Effect, at [3]float64, d particles.Draw, _ uint32) {
	opts := s.packet()
	defer s.writers.Put(opts)
	colour := int32(e.Colour)
	if colour == 0 {
		colour = -1
	}
	switch e.Java {
	case "dust":
		opts.Int32(colour & 0xffffff)
		opts.Float32(e.Size)
	case "dust_color_transition":
		opts.Int32(colour & 0xffffff)
		opts.Int32(int32(e.Colour2) & 0xffffff)
		opts.Float32(e.Size)
	case "entity_effect", "tinted_leaves", "flash":
		opts.Int32(colour)
	case "effect", "instant_effect":
		opts.Int32(colour)
		opts.Float32(1)
	case "dragon_breath":
		opts.Float32(1)
	case "item":
		item, ok := v778.Builtin["minecraft:item"]["minecraft:"+e.Item]
		if !ok {
			return
		}
		opts.VarInt(s.itemID(item)) // ItemStackTemplate: item, count, empty component patch
		opts.VarInt(1)
		opts.VarInt(0)
		opts.VarInt(0)
	default:
		if particles.NeedsData(e.Java) {
			return // a block's particles: which one it shows is not known here
		}
	}
	w := s.packet()
	if s.ver.Native() {
		if !play.WriteParticle(w, s.ver, "minecraft:"+e.Java, opts.B) {
			s.writers.Put(w)
			return
		}
	} else {
		id, ok := s.namedParticleID(e.Java)
		if !ok {
			s.writers.Put(w)
			return
		}
		w.VarInt(id)
		w.Raw(opts.B)
	}
	s.particleAt(w, false, mgl64.Vec3(at).Add(mgl64.Vec3(d.At)), float32(d.Spread[0]), float32(d.Spread[1]), float32(d.Spread[2]), float32(d.Speed), int32(d.Count))
}

// tickEffects goes on with the running effects.
func (s *Session) tickEffects() {
	s.lockEffects()
	defer s.running.mu.Unlock()
	s.running.Tick()
}

// clearEffects ends every running effect, stopEffects those of one model.
func (s *Session) clearEffects() {
	s.running.mu.Lock()
	defer s.running.mu.Unlock()
	s.running.Clear()
}

func (s *Session) stopEffects(a *modelAnim) {
	s.running.mu.Lock()
	defer s.running.mu.Unlock()
	s.running.Stop(a, nil)
}

// emit has the model's animations play their particle effects. They start them while they are
// stepped, with s.running locked (tickModels).
func (s *Session) emit(a *modelAnim) {
	a.st.Emit(&s.running.Emitters, a, func(p [3]float64) ([3]float64, bool) {
		if a.dist > effectRange {
			return p, false
		}
		sin, cos := math.Sincos(a.st.In.BodyYaw * math.Pi / 180)
		v := mgl64.Vec3(p).Mul(a.f * a.st.Scale())
		return a.pos.Add(mgl64.Vec3{v[0]*cos - v[2]*sin, v[1], v[0]*sin + v[2]*cos}), true
	})
}
