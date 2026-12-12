package block

// SnowBricks is a decorative block crafted from snow blocks (Bedrock 1.26.70). It does not melt and
// drops itself when mined with a shovel.
type SnowBricks struct {
	solid
}

// BreakInfo ...
func (s SnowBricks) BreakInfo() BreakInfo {
	return newBreakInfo(0.5, shovelEffective, shovelEffective, oneOf(s)).withBlastResistance(2.5)
}

// EncodeItem ...
func (SnowBricks) EncodeItem() (name string, meta int16) {
	return "minecraft:snow_bricks", 0
}

// EncodeBlock ...
func (SnowBricks) EncodeBlock() (string, map[string]any) {
	return "minecraft:snow_bricks", nil
}
