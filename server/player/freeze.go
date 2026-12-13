package player

import (
	"github.com/df-mc/dragonfly/server/block"
)

// freezeTicksMax is how many ticks in powder snow freeze an entity fully (Java fallback: no Bedrock data
// in the dump; Entity.getTicksRequiredToFreeze, 140). Fully frozen, it takes 1 freezing damage every 40
// ticks; out of the snow it thaws 2 ticks a tick.
const freezeTicksMax = 140

// SetInPowderSnow marks the player as inside powder snow for this tick (block.PowderSnow).
func (p *Player) SetInPowderSnow() { p.inPowderSnow = true }

// FreezeTicks returns how long the player has been freezing, from 0 to 140 ticks.
func (p *Player) FreezeTicks() int { return p.freezeTicks }

// FreezeTicksMax returns the freeze ticks at which the player is fully frozen.
func (p *Player) FreezeTicksMax() int { return freezeTicksMax }

// canFreeze reports whether the player freezes in powder snow: not in a game mode without damage, and not
// wearing any leather armour.
func (p *Player) canFreeze() bool {
	return p.GameMode().AllowsTakingDamage() && !block.WearsFreezeImmuneArmour(p.Armour().Items())
}

// tickFreezing counts the freezing time up in powder snow and down outside it, hurting a fully frozen
// player every two seconds. The viewers learn the new value (the frost overlay, the shaking).
func (p *Player) tickFreezing(current int64) {
	in := p.inPowderSnow
	p.inPowderSnow = false
	old := p.freezeTicks
	if in && p.canFreeze() {
		p.freezeTicks = min(freezeTicksMax, p.freezeTicks+1)
	} else {
		p.freezeTicks = max(0, p.freezeTicks-2)
	}
	if p.freezeTicks != old {
		p.updateState()
	}
	if p.freezeTicks >= freezeTicksMax && current%40 == 0 && p.canFreeze() {
		p.Hurt(1, block.FreezeDamageSource{})
	}
}
