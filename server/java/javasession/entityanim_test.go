package javasession

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/javapack"
	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/go-gl/mathgl/mgl64"
)

// convertedTestModel converts a small pack: a mob of two bones that move each their own way.
func convertedTestModel(t *testing.T) *EntityModel {
	t.Helper()
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := range 256 {
		img.Set(i%16, i/16, color.NRGBA{R: 60, G: 20, B: 90, A: 255})
	}
	var tex bytes.Buffer
	if err := png.Encode(&tex, img); err != nil {
		t.Fatal(err)
	}
	for p, b := range map[string]string{
		"manifest.json": `{"header":{"name":"a","uuid":"0"}}`,
		"entity/a.json": `{"minecraft:client_entity":{"description":{"identifier":"test:animated","textures":{"default":"textures/entity/a"},
"geometry":{"default":"geometry.a"},"animations":{"idle":"animation.a"},"scripts":{"animate":["idle"]}}}}`,
		"models/entity/a.geo.json": `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.a","texture_width":16,"texture_height":16},
"bones":[{"name":"b","pivot":[0,8,0],"cubes":[{"origin":[-2,4,-2],"size":[4,4,4],"uv":[0,0]}]},{"name":"c","pivot":[0,16,0],"cubes":[{"origin":[-1,14,-1],"size":[2,2,2],"uv":[0,0]}]}]}]}`,
		"animations/a.json": `{"animations":{"animation.a":{"loop":true,"bones":{"b":{"position":[0,"math.sin(q.anim_time*90)*4",0]},
"c":{"rotation":[0,"q.anim_time*90",0],"position":["math.cos(q.anim_time*90)*4",0,0]}}}}}`,
		"textures/entity/a.png": tex.String(),
	} {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src, err := javapack.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := javapack.Convert(&javapack.Input{Packs: []*javapack.Source{src}, PartsOnly: true, Hurtable: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	return ConvertedModel(res.Entities["test:animated"])
}

// The parts of an animated model ride its stand-in: the client is told of the stand-in's moves only,
// at the pace of its type, and of nothing else while the mob is pushed along every tick.
func TestAnimatedModelRidesStandIn(t *testing.T) {
	const name = "test:animated"
	m := convertedTestModel(t)
	if m.Anim == nil || len(m.Anim.Parts) != 2 {
		t.Fatalf("model %+v, want an animated one of 2 parts", m)
	}
	RegisterEntityAlias(name, "minecraft:creeper")
	defer delete(javaEntityName, name)
	RegisterEntityModel(name, func(world.Entity) *EntityModel { return m })
	defer RegisterEntityModel(name, nil)

	s := mobTestSession()
	e := newFakeMob(name)
	s.entityIDs[e.H()] = 9
	s.viewModel(e, 9, e.pos, e.rot)
	if len(s.modelParts[9]) != 2 {
		t.Fatalf("drawn as %d displays, want 2", len(s.modelParts[9]))
	}
	count := func() (n map[int32]int) {
		n = map[int32]int{}
		for _, p := range s.take() {
			n[p.id]++
		}
		return n
	}
	if n := count(); n[v778.ClientboundPlaySetPassengers] != 1 || n[v778.ClientboundPlayAddEntity] != 2 {
		t.Fatalf("drawn with %v, want 2 displays riding the stand-in", n)
	}
	if iv := s.EntityUpdateInterval(e); iv != 3 {
		t.Fatalf("update interval %d, want a creeper's 3", iv)
	}
	a := s.ridingModel(9)
	for i := range 3 {
		pos := e.pos.Add(mgl64.Vec3{0.1 * float64(i+1), 0, 0})
		s.ViewEntityMovement(e, pos, e.rot, true)
		s.ViewEntityVelocity(e, mgl64.Vec3{0.1, 0, 0})
	}
	if n := count(); len(n) != 0 {
		t.Fatalf("sent %v while moved every tick, want nothing before the tick loop", n)
	}
	if !a.moves || a.to.Sub(e.pos).Len() < 0.29 {
		t.Fatalf("move kept: %v to %v, want the last one", a.moves, a.to)
	}
	s.flashModel(9)
	if n := count(); n[v778.ClientboundPlaySetEntityData] != 2 {
		t.Fatalf("hurt: sent %v, want both displays' red items", n)
	}
	s.hideModel(9)
	if s.ridingModel(9) != nil || len(s.modelParts[9]) != 0 {
		t.Fatal("still there after hideModel")
	}
}
