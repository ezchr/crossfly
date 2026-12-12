package item

import (
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/sound"
)

// IceBall is a throwable item dropped by frostbites (Bedrock 1.26.70). Thrown, it flies as the
// minecraft:ice_ball projectile of its entity definition (item components minecraft:throwable with launch
// power 1 and minecraft:projectile minecraft:ice_ball, max stack size 16).
type IceBall struct{}

// ThrowDefinedProjectile throws the projectile with the entity definition id from the eyes of user, the
// way the minecraft:throwable item component does. The full build's mob package sets it; without it
// (the core build) items like IceBall cannot be thrown.
var ThrowDefinedProjectile func(tx *world.Tx, user User, id string) bool

// MaxCount ...
func (IceBall) MaxCount() int {
	return 16
}

// Use ...
func (IceBall) Use(tx *world.Tx, user User, ctx *UseContext) bool {
	if ThrowDefinedProjectile == nil || !ThrowDefinedProjectile(tx, user, "minecraft:ice_ball") {
		return false
	}
	tx.PlaySound(user.Position(), sound.ItemThrow{})
	ctx.SubtractFromCount(1)
	return true
}

// EncodeItem ...
func (IceBall) EncodeItem() (name string, meta int16) {
	return "minecraft:ice_ball", 0
}
