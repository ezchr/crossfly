package javasession

import (
	"testing"

	jchunk "github.com/ezchr/go-mcjava/chunk"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// TestChunkBiomesPerProtocol encodes a section with several biomes with the encoder each client
// version gets and decodes it as that version's client would: 26.4 (778) per-block biomes, 26.3
// (777) and 26.2 (776) biome cells, with their light mask forms.
func TestChunkBiomesPerProtocol(t *testing.T) {
	for _, p := range []int32{776, 777, 778} {
		v := version.ByProtocol(p)
		if v == nil {
			t.Fatalf("no version %d", p)
		}
		bi := blocksFor(v)
		enc := bi.encoder
		if enc == nil {
			enc = encoder
		}
		var col jchunk.Column
		col.Sections = make([]jchunk.Section, 1)
		sec := &col.Sections[0]
		for i := range sec.Biomes {
			sec.Biomes[i] = uint32(i % 5)
		}
		col.SkyLight = make([]jchunk.Light, 3)
		col.BlockLight = make([]jchunk.Light, 3)
		w := &wire.Writer{}
		if err := enc.Encode(w, &col); err != nil {
			t.Fatalf("%d: encode: %v", p, err)
		}
		dec := jchunk.NewDecoder(v.BlockStates, v.Biomes)
		dec.SetProtocol(p)
		var got jchunk.Column
		r := wire.NewReader(w.B)
		if err := dec.Decode(r, &got); err != nil {
			t.Fatalf("%d: decode: %v", p, err)
		}
		if r.Len() != 0 {
			t.Fatalf("%d: %d bytes left after decode", p, r.Len())
		}
		if len(got.Sections) != 1 {
			t.Fatalf("%d: %d sections", p, len(got.Sections))
		}
		if got.Sections[0].Biomes != sec.Biomes {
			t.Fatalf("%d: biomes differ after round trip", p)
		}
		if p >= 778 && len(got.Sections[0].BlockBiomes) != jchunk.SectionBlocks {
			t.Fatalf("%d: no per-block biomes", p)
		}
	}
}
