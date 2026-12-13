//go:build crossfly_full

package mob

import (
	"github.com/df-mc/dragonfly/server/block"
)

// freezeTicksMax is how many ticks in powder snow freeze a mob fully (Java fallback: no Bedrock data in
// the dump; Entity.getTicksRequiredToFreeze, 140). Fully frozen, it takes 1 freezing damage every 40
// ticks (minecraft:freezing_immune cancels it, minecraft:freezing_vulnerable multiplies it); out of the
// snow it thaws 2 ticks a tick.
const freezeTicksMax = 140

// SetInPowderSnow marks the mob as inside powder snow for this tick (block.PowderSnow).
func (m *Mob) SetInPowderSnow() { m.s.inPowderSnow = true }

// InPowderSnow reports whether the mob was inside powder snow in its last tick.
func (m *Mob) InPowderSnow() bool { return m.s.wasInPowderSnow }

// FreezeTicks returns how long the mob has been freezing, from 0 to 140 ticks.
func (m *Mob) FreezeTicks() int { return m.s.freezeTicks }

// FreezeTicksMax returns the freeze ticks at which the mob is fully frozen.
func (m *Mob) FreezeTicksMax() int { return freezeTicksMax }

// SetIgnoresPowderSnowSlowdown is minecraft:block_movement_slowdown_immunity with minecraft:powder_snow.
func (m *Mob) SetIgnoresPowderSnowSlowdown(v bool) { m.s.ignorePowderSnow = v }

// IgnoresPowderSnowSlowdown reports whether powder snow does not slow the mob down.
func (m *Mob) IgnoresPowderSnowSlowdown() bool { return m.s.ignorePowderSnow }

// tickFreezing counts the mob's freezing time up in powder snow and down outside it. Mobs that are immune
// to freezing (minecraft:freezing_immune: strays, zombies since 1.26.70, ...) or wear leather armour do
// not freeze.
func (m *Mob) tickFreezing() {
	s := m.s
	in := s.inPowderSnow
	s.wasInPowderSnow, s.inPowderSnow = in, false
	old := s.freezeTicks
	canFreeze := !m.HasComponent("minecraft:freezing_immune") && !block.WearsFreezeImmuneArmour(m.Armour().Items())
	if in && canFreeze {
		s.freezeTicks = min(freezeTicksMax, s.freezeTicks+1)
	} else {
		s.freezeTicks = max(0, s.freezeTicks-2)
	}
	if s.freezeTicks != old && (old == 0 || s.freezeTicks == 0 || s.freezeTicks%10 == 0) {
		m.RefreshState()
	}
	if canFreeze && s.freezeTicks >= freezeTicksMax && s.ticks%40 == 0 {
		m.Hurt(1, block.FreezeDamageSource{})
	}
}
