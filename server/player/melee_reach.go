package player

import (
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// ExtendMeleeReach, if set, is asked about a melee hit whose target is out of the attacker's reach
// where the target is now. Returning true accepts the hit anyway, for example because the target was
// in reach where the attacker saw it (see world.EntityHandle.PositionAt). It runs in the attacker's
// world transaction and must not block.
var ExtendMeleeReach func(p *Player, e world.Entity) bool

// CanReach reports whether p can reach pos with its current range: 8 blocks, 14 in creative.
func (p *Player) CanReach(pos mgl64.Vec3) bool { return p.canReach(pos) }

// canReachEntity reports whether p can reach e for a melee hit.
func (p *Player) canReachEntity(e world.Entity) bool {
	if p.canReach(e.Position()) {
		return true
	}
	return ExtendMeleeReach != nil && ExtendMeleeReach(p, e)
}
