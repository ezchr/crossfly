//go:build crossfly_full

package combat

import (
	"math"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// throwDefined throws the projectile of the entity definition id from the eyes of user along its look
// direction at the projectile's own power (the minecraft:throwable item component with launch power 1,
// as the ice ball item has).
func throwDefined(tx *world.Tx, user item.User, id string) bool {
	s := projectileSpecOf(id)
	if s == nil {
		return false
	}
	pos := user.Position()
	if e, ok := user.(interface{ EyeHeight() float64 }); ok {
		pos[1] += e.EyeHeight()
	}
	pos = pos.Add(mgl64.Vec3{0, s.offset[1]})
	vel := user.Rotation().Vec3().Mul(s.power)
	rot := cube.Rotation{mgl64.RadToDeg(math.Atan2(-vel[0], vel[2])), -mgl64.RadToDeg(math.Atan2(vel[1], math.Hypot(vel[0], vel[2])))}
	opts := world.EntitySpawnOpts{Position: pos, Velocity: vel, Rotation: rot}
	tx.AddEntity(opts.New(definedProjectileType{spec: s}, behaviourConfig{newMobProjectile(s, user.H(), nil)}))
	return true
}
