package block_test

import (
	"sync"
	"testing"
	_ "unsafe"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/item/recipe"
	"github.com/df-mc/dragonfly/server/world"
)

// The packed ice and snow brick sets of Bedrock 1.26.70: every block, slab, stairs and wall resolves to
// the BDS 1.26.70 state name and back.
func TestIceSnowBricks2670(t *testing.T) {
	berryWorld(t)
	want := map[string]world.Block{
		"minecraft:packed_ice_bricks":   block.PackedIceBricks{},
		"minecraft:chiseled_packed_ice": block.ChiseledPackedIce{},
		"minecraft:snow_bricks":         block.SnowBricks{},
	}
	for name, b := range want {
		if got, _ := b.EncodeBlock(); got != name {
			t.Fatalf("%T encodes as %v, want %v", b, got, name)
		}
		if _, ok := world.BlockByName(name, nil); !ok {
			t.Fatalf("%v is not registered", name)
		}
	}
	for _, base := range []world.Block{block.PackedIceBricks{}, block.SnowBricks{}} {
		for _, b := range []world.Block{block.Slab{Block: base}, block.Slab{Block: base, Double: true}, block.Stairs{Block: base}, block.Wall{Block: base}} {
			name, props := b.EncodeBlock()
			got, ok := world.BlockByName(name, props)
			if !ok {
				t.Fatalf("%v %v is not registered", name, props)
			}
			if got != b {
				t.Fatalf("%v %v decodes to %#v, want %#v", name, props, got, b)
			}
		}
	}
}

// The vanilla crafting recipes of the new blocks resolve now that the blocks exist.
func TestIceSnowBrickRecipes2670(t *testing.T) {
	berryWorld(t)
	vanillaRecipesOnce.Do(recipeRegisterVanilla)
	outputs := map[string]bool{
		"minecraft:packed_ice_bricks": false, "minecraft:chiseled_packed_ice": false,
		"minecraft:packed_ice_brick_slab": false, "minecraft:packed_ice_brick_stairs": false,
		"minecraft:packed_ice_brick_wall": false, "minecraft:snow_bricks": false,
		"minecraft:snow_brick_slab": false, "minecraft:snow_brick_stairs": false, "minecraft:snow_brick_wall": false,
	}
	for _, r := range recipe.Recipes() {
		for _, o := range r.Output() {
			name, _ := o.Item().EncodeItem()
			if _, ok := outputs[name]; ok {
				outputs[name] = true
			}
		}
	}
	for name, found := range outputs {
		if !found {
			t.Errorf("no recipe makes %v", name)
		}
	}
}

var vanillaRecipesOnce sync.Once

// recipeRegisterVanilla registers the vanilla recipes, as server.Config does on start.
//
//go:linkname recipeRegisterVanilla github.com/df-mc/dragonfly/server/item/recipe.registerVanilla
func recipeRegisterVanilla()
