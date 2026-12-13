package block

import (
	"strings"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/sound"
	"github.com/go-gl/mathgl/mgl64"
)

// PowderSnow is a block of loose snow that entities sink into. Entities inside it freeze, unless they wear
// leather armour, and anything burning that walks into it is put out (and melts it). With leather boots on,
// a player walks on top of it and climbs it. It drops nothing: it is only picked up with an empty bucket.
//
// Players and Java Edition players move themselves (the client sinks, slows and keeps them from jumping
// out), so the server only freezes them, clears their fall distance and puts out fire.
type PowderSnow struct {
	empty
	transparent
}

// PowderSnow is implemented because other packages need to identify this block but cannot import the
// block package's types without a cycle.
func (PowderSnow) PowderSnow() {}

// powderSnowFreezer is an entity that freezes in powder snow (players and mobs).
type powderSnowFreezer interface {
	// SetInPowderSnow marks the entity as inside powder snow for the current tick.
	SetInPowderSnow()
}

// EntityInside freezes the entity, resets its fall distance (falling into powder snow does no damage),
// puts out its fire, melting the snow, and, for entities the server moves, slows it down.
//
// Java fallback for the speeds (no Bedrock data in the dump): Entity.makeStuckInBlock(0.9, 1.5, 0.9) turns
// into a slower fall and less horizontal speed here, as Dragonfly keeps velocities instead of stuck
// multipliers.
func (p PowderSnow) EntityInside(pos cube.Pos, tx *world.Tx, e world.Entity) {
	if f, ok := e.(fallDistanceEntity); ok {
		f.ResetFallDistance()
	}
	if f, ok := e.(powderSnowFreezer); ok {
		f.SetInPowderSnow()
	}
	if f, ok := e.(flammableEntity); ok && f.OnFireDuration() > 0 {
		// A burning entity is put out and the powder snow melts away.
		f.Extinguish()
		breakBlockNoDrops(p, pos, tx)
		return
	}
	if im, ok := e.(interface{ IgnoresPowderSnowSlowdown() bool }); ok && im.IgnoresPowderSnowSlowdown() {
		return
	}
	if v, ok := e.(velocityEntity); ok && !movesClientSide(e) {
		vel := v.Velocity()
		vel[0] *= 0.9
		vel[2] *= 0.9
		if vel[1] < -0.12 {
			vel[1] = -0.12
		} else if vel[1] > 0 {
			vel[1] *= 0.5
		}
		v.SetVelocity(vel)
	}
}

// Activate fills an empty bucket with the powder snow.
func (p PowderSnow) Activate(pos cube.Pos, _ cube.Face, tx *world.Tx, u item.User, ctx *item.UseContext) bool {
	held, _ := u.HeldItems()
	if b, ok := held.Item().(item.Bucket); !ok || !b.Empty() {
		return false
	}
	tx.SetBlock(pos, nil, nil)
	tx.PlaySound(pos.Vec3Centre(), sound.BucketFillPowderSnow{})
	ctx.SubtractFromCount(1)
	ctx.NewItem = item.NewStack(PowderSnowBucket{}, 1)
	ctx.NewItemSurvivalOnly = true
	return true
}

// BreakInfo ...
func (p PowderSnow) BreakInfo() BreakInfo {
	return newBreakInfo(0.25, alwaysHarvestable, shovelEffective, func(item.Tool, []item.Enchantment) []item.Stack {
		return nil
	})
}

// EncodeItem ...
func (PowderSnow) EncodeItem() (name string, meta int16) {
	return "minecraft:powder_snow", 0
}

// EncodeBlock ...
func (PowderSnow) EncodeBlock() (string, map[string]any) {
	return "minecraft:powder_snow", nil
}

// PowderSnowBucket is a bucket of powder snow. Used on a block it places the powder snow and gives the
// empty bucket back; used on a cauldron it fills the cauldron with powder snow.
type PowderSnowBucket struct{}

// MaxCount ...
func (PowderSnowBucket) MaxCount() int { return 1 }

// UseOnBlock places the powder snow.
func (b PowderSnowBucket) UseOnBlock(pos cube.Pos, face cube.Face, _ mgl64.Vec3, tx *world.Tx, user item.User, ctx *item.UseContext) bool {
	pos, _, used := firstReplaceable(tx, pos, face, PowderSnow{})
	if !used {
		return false
	}
	place(tx, pos, PowderSnow{}, user, ctx)
	if !placed(ctx) {
		return false
	}
	tx.PlaySound(pos.Vec3Centre(), sound.BucketEmptyPowderSnow{})
	ctx.NewItem = item.NewStack(item.Bucket{}, 1)
	ctx.NewItemSurvivalOnly = true
	return true
}

// EncodeItem ...
func (PowderSnowBucket) EncodeItem() (name string, meta int16) {
	return "minecraft:powder_snow_bucket", 0
}

// FreezeDamageSource is the damage an entity takes when it has been frozen in powder snow for too long.
type FreezeDamageSource struct{}

func (FreezeDamageSource) ReducedByResistance() bool { return true }
func (FreezeDamageSource) ReducedByArmour() bool     { return false }
func (FreezeDamageSource) Fire() bool                { return false }
func (FreezeDamageSource) IgnoreTotem() bool         { return false }

// DamageCause is the Bedrock damage cause, "freezing".
func (FreezeDamageSource) DamageCause() string { return "freezing" }

// WearsFreezeImmuneArmour reports whether any of the armour items is leather, which keeps the wearer from
// freezing (and, for boots, lets it stand on powder snow).
func WearsFreezeImmuneArmour(armour []item.Stack) bool {
	for _, s := range armour {
		if s.Empty() {
			continue
		}
		if name, _ := s.Item().EncodeItem(); strings.HasPrefix(name, "minecraft:leather_") {
			return true
		}
	}
	return false
}
