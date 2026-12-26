package chunk

import (
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// stoneRegistry is a BlockRegistry in which 0 is air and every other block fully blocks light.
type stoneRegistry struct{ BlockRegistry }

func (stoneRegistry) AirRuntimeID() uint32 { return 0 }
func (stoneRegistry) FilteringBlock(rid uint32) uint8 {
	if rid == 0 {
		return 0
	}
	return 15
}

// TestHeightMapColumns verifies that the height map follows edits of single columns, and edits made
// through a sub chunk after InvalidateHeightMap.
func TestHeightMapColumns(t *testing.T) {
	c := New(stoneRegistry{}, cube.Range{-64, 63})
	check := func() {
		t.Helper()
		want := make(HeightMap, 256)
		for x := uint8(0); x < 16; x++ {
			for z := uint8(0); z < 16; z++ {
				want.Set(x, z, c.highestLightBlocker(x, z, true))
			}
		}
		if got := c.HeightMap(); !slices.Equal(got, want) {
			t.Fatalf("height map %v, want %v", got, want)
		}
	}
	check()
	c.SetBlock(3, 10, 7, 0, 1)
	c.SetBlock(15, -20, 15, 0, 1)
	check()
	c.SetBlock(3, 10, 7, 0, 0)
	c.SetBlock(3, 5, 8, 1, 1) // The second layer does not count.
	check()
	c.SubChunk(40).SetBlock(1, 8, 2, 0, 1)
	c.InvalidateHeightMap()
	check()
}

// TestSubChunkHeightMaps verifies the height map type and heights sent for sub chunks above, at and
// below the surface.
func TestSubChunkHeightMaps(t *testing.T) {
	c := New(stoneRegistry{}, cube.Range{-64, 63})
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 16; z++ {
			c.SetBlock(x, 2, z, 0, 1)
		}
	}
	c.SetBlock(5, 20, 9, 0, 1)

	m := NewSubChunkHeightMaps(c)
	for index, want := range []byte{
		protocol.HeightMapDataTooHigh, protocol.HeightMapDataTooHigh, protocol.HeightMapDataTooHigh, protocol.HeightMapDataTooHigh,
		protocol.HeightMapDataHasData, protocol.HeightMapDataHasData, protocol.HeightMapDataTooLow, protocol.HeightMapDataTooLow,
	} {
		typ, data := m.At(int16(index))
		if _, ok := data.Value(); typ != want || ok != (want == protocol.HeightMapDataHasData) {
			t.Fatalf("sub chunk %d: type %d with data %v, want type %d", index, typ, ok, want)
		}
	}
	_, data := m.At(4)
	if h, _ := data.Value(); h[9][5] != 16 || h[0][0] != 3 {
		t.Fatalf("surface sub chunk: heights %d and %d, want 16 and 3", h[9][5], h[0][0])
	}
	_, data = m.At(5)
	if h, _ := data.Value(); h[9][5] != 5 || h[0][0] != -1 {
		t.Fatalf("sub chunk above: heights %d and %d, want 5 and -1", h[9][5], h[0][0])
	}
}
