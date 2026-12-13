//go:build crossfly_full

package javamap

import "testing"

// The state names must come from the same Java version as the generated tables: the state ids of one index the
// other, and a stale list names other blocks (Java red_concrete read as an acacia door).
func TestJavaStateDataMatchesTables(t *testing.T) {
	if n := len(blockDescriptions()); n != JavaStateCount {
		t.Fatalf("block_state_data.json.gz has %d states, the tables %d: regenerate both with javamapupdate", n, JavaStateCount)
	}
	for name, b := range javaBlockIndex() {
		if b.Default < 0 {
			t.Errorf("%s has no default state", name)
		}
	}
	for _, name := range []string{"red_concrete", "smooth_stone", "glass_pane", "oak_slab", "lantern"} {
		b, _ := JavaBlockByName(name)
		id, err := b.State(nil)
		if err != nil {
			t.Fatal(err)
		}
		r, ok := BedrockRuntimeID(id, nil)
		if !ok {
			t.Fatalf("%s: no Bedrock state", name)
		}
		if got, _, _ := JavaStateProperties(DefaultBlockStates()[r]); got != "minecraft:"+name {
			t.Errorf("%s: Bedrock state %d shows as %s", name, r, got)
		}
	}
}
