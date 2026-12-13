package block

import (
	"math/rand/v2"
	"sync"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/sound"
)

// BrittleIce is thin ice (Bedrock 1.26.70) that cracks when living entities walk on it and breaks after
// three cracks, taking the brittle ice next to it one crack further. It melts near bright light like ice,
// breaks into nothing (no water) and drops itself only with silk touch. Strays and frostbites
// (minecraft:can_stand_on_brittle_ice) do not crack it.
//
// Java fallback for the cracking (no Bedrock data in the dump; BDS 1.26.70 only names the block and
// CanStandOnBrittleIceComponent): BrittleIceBlock/CrackingIceBlock of Java 26.4, one crack at most every 24
// ticks per block.
type BrittleIce struct {
	solid
	transparent

	// Age is how cracked the ice is, from 0 to 3. Stepped on at 3, it breaks.
	Age int
}

// brittleIceDelay is BrittleIceBlock.TICK_DELAY: after a crack the block does not crack again for 24 ticks.
const brittleIceDelay = 24

type brittleIceKey struct {
	w   *world.World
	pos cube.Pos
}

// brittleIceCooldown holds, per block, the world tick it may crack again at (Java's pending scheduled tick).
var brittleIceCooldown sync.Map

// Friction ...
func (BrittleIce) Friction() float64 { return 0.98 }

// LightDiffusionLevel ...
func (BrittleIce) LightDiffusionLevel() uint8 { return 2 }

// EntityStepOn cracks the ice under a living entity that is not light enough to stand on it.
func (b BrittleIce) EntityStepOn(pos cube.Pos, tx *world.Tx, e world.Entity) {
	if _, living := e.(interface{ Health() float64 }); !living {
		return
	}
	if c, ok := e.(interface{ HasComponent(string) bool }); ok && c.HasComponent("minecraft:can_stand_on_brittle_ice") {
		return
	}
	key := brittleIceKey{w: tx.World(), pos: pos}
	now := tx.CurrentTick()
	if until, ok := brittleIceCooldown.Load(key); ok && now < until.(int64) {
		return
	}
	brittleIceCooldown.Store(key, now+brittleIceDelay)
	if b.slightlyMelt(pos, tx) {
		// It broke: the brittle ice around it cracks once (and breaks if it was cracked through).
		for _, f := range cube.Faces() {
			side := pos.Side(f)
			if n, ok := tx.Block(side).(BrittleIce); ok && !n.slightlyMelt(side, tx) {
				brittleIceCooldown.Store(brittleIceKey{w: tx.World(), pos: side}, now+brittleIceDelay)
			}
		}
	}
}

// slightlyMelt cracks the ice one stage, or breaks it when it is cracked through. It reports whether the
// ice broke.
func (b BrittleIce) slightlyMelt(pos cube.Pos, tx *world.Tx) bool {
	if b.Age < 3 {
		tx.SetBlock(pos, BrittleIce{Age: b.Age + 1}, nil)
		tx.PlaySound(pos.Vec3Centre(), sound.BrittleIceCrack{Block: b, Particles: b.Age == 0})
		return false
	}
	brittleIceCooldown.Delete(brittleIceKey{w: tx.World(), pos: pos})
	breakBlockNoDrops(b, pos, tx)
	return true
}

// RandomTick melts the ice away next to bright light, like ice (into air, not water).
func (b BrittleIce) RandomTick(pos cube.Pos, tx *world.Tx, _ *rand.Rand) {
	for _, f := range cube.Faces() {
		if tx.BlockLight(pos.Side(f)) > 11 {
			breakBlockNoDrops(b, pos, tx)
			return
		}
	}
}

// BreakInfo ...
func (b BrittleIce) BreakInfo() BreakInfo {
	return newBreakInfo(0.5, alwaysHarvestable, pickaxeEffective, silkTouchOnlyDrop(BrittleIce{}))
}

// EncodeItem ...
func (BrittleIce) EncodeItem() (name string, meta int16) {
	return "minecraft:brittle_ice", 0
}

// EncodeBlock ...
func (b BrittleIce) EncodeBlock() (string, map[string]any) {
	return "minecraft:brittle_ice", map[string]any{"age": int32(b.Age)}
}

// allBrittleIce returns all brittle ice states.
func allBrittleIce() (b []world.Block) {
	for age := 0; age <= 3; age++ {
		b = append(b, BrittleIce{Age: age})
	}
	return
}
