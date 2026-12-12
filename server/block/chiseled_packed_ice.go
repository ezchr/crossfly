package block

import "github.com/df-mc/dragonfly/server/world/sound"

// ChiseledPackedIce is a decorative block made from two packed ice brick slabs (Bedrock 1.26.70).
type ChiseledPackedIce struct {
	solid
}

// Instrument ...
func (ChiseledPackedIce) Instrument() sound.Instrument {
	return sound.Chimes()
}

// BreakInfo ...
func (c ChiseledPackedIce) BreakInfo() BreakInfo {
	return newBreakInfo(0.5, pickaxeHarvestable, pickaxeEffective, oneOf(c)).withBlastResistance(2.5)
}

// EncodeItem ...
func (ChiseledPackedIce) EncodeItem() (name string, meta int16) {
	return "minecraft:chiseled_packed_ice", 0
}

// EncodeBlock ...
func (ChiseledPackedIce) EncodeBlock() (string, map[string]any) {
	return "minecraft:chiseled_packed_ice", nil
}
