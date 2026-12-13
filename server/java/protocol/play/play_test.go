package play

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/df-mc/dragonfly/server/java/protocol/version"
	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

func hexOf(f func(w *wire.Writer)) string {
	var w wire.Writer
	f(&w)
	return hex.EncodeToString(w.B)
}

// Parser ids and properties from the registries reports of each version.
func TestWriteArgument(t *testing.T) {
	for _, c := range []struct {
		v    *version.Version
		a    Argument
		want string
	}{
		{version.Newest, ArgWord, "3e"},
		{version.Newest, ArgGreedy, "14"},
		{version.Newest, ArgInteger, "1800"},
		{version.Newest, ArgEntity, "0c03"},
		{version.Newest, ArgVec3, "3d01"},
		{version.Newest, ArgBool, "04"},
		{version.V777, ArgWord, "0500"},
		{version.V777, ArgGreedy, "0502"},
		{version.V777, ArgDouble, "0200"},
		{version.V777, ArgVec3, "0a"},
		{version.V776, ArgEntity, "0603"},
	} {
		if got := hexOf(func(w *wire.Writer) { WriteArgument(w, c.v, c.a, 3) }); got != c.want {
			t.Errorf("%s arg %d: %s, want %s", c.v.Name, c.a, got, c.want)
		}
	}
}

func TestPlayerAction(t *testing.T) {
	for _, c := range []struct {
		v        *version.Version
		in, want int32
	}{
		{version.Newest, 7, 7}, {version.Newest, 9, 9},
		{version.V777, 6, 6}, {version.V777, 7, 8}, {version.V777, 8, 9},
		{version.V776, 0, 0}, {version.V776, 1, 2}, {version.V776, 6, 8}, {version.V776, 7, 9},
	} {
		if got := PlayerAction(c.v, c.in); got != c.want {
			t.Errorf("%s %d: %d, want %d", c.v.Name, c.in, got, c.want)
		}
	}
}

// 26.4 drops the seed (8 bytes) and the debug flag; the position sync gains 4 bytes of head yaw.
func TestLayouts(t *testing.T) {
	s := &SpawnInfo{Dimension: "minecraft:overworld", PreviousGameMode: -1, SeaLevel: 63}
	n := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.Newest, s) })
	o := hexOf(func(w *wire.Writer) { WriteSpawnInfo(w, version.V777, s) })
	if len(o)-len(n) != 2*9 {
		t.Errorf("spawn info: %s vs %s", n, o)
	}
	var a, b wire.Writer
	EntityPositionSync(&a, version.Newest, 1, 0, 0, 0, 1, 2, 3, true)
	EntityPositionSync(&b, version.V776, 1, 0, 0, 0, 1, 2, 3, true)
	if len(a.B)-len(b.B) != 4 || !bytes.Equal(a.B[:len(b.B)-1], b.B[:len(b.B)-1]) {
		t.Errorf("position sync: %x vs %x", a.B, b.B)
	}
	if AddEntityMotion(&a, version.V777, 1, 0, 0, 0) {
		t.Error("add_entity_motion for 26.3")
	}
}
