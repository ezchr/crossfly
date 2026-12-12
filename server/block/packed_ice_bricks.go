package block

import "github.com/df-mc/dragonfly/server/world/sound"

// PackedIceBricks is a decorative block crafted from packed ice (Bedrock 1.26.70). Unlike packed ice it
// is not slippery and drops itself when mined with a pickaxe.
type PackedIceBricks struct {
	solid
}

// Instrument ...
func (PackedIceBricks) Instrument() sound.Instrument {
	return sound.Chimes()
}

// BreakInfo ...
func (p PackedIceBricks) BreakInfo() BreakInfo {
	return newBreakInfo(0.5, pickaxeHarvestable, pickaxeEffective, oneOf(p)).withBlastResistance(2.5)
}

// EncodeItem ...
func (PackedIceBricks) EncodeItem() (name string, meta int16) {
	return "minecraft:packed_ice_bricks", 0
}

// EncodeBlock ...
func (PackedIceBricks) EncodeBlock() (string, map[string]any) {
	return "minecraft:packed_ice_bricks", nil
}
