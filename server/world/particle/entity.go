package particle

import "image/color"

// HugeExplosion is a particle shown when TNT or a creeper explodes.
type HugeExplosion struct{ particle }

// EndermanTeleport is a particle that shows up when an enderman teleports.
type EndermanTeleport struct{ particle }

// SnowballPoof is a particle shown when a snowball collides with something.
type SnowballPoof struct{ particle }

// EggSmash is a particle shown when an egg smashes on something.
type EggSmash struct{ particle }

// Heart is the heart particle an animal shows while in love.
type Heart struct{ particle }

// Named is a vanilla particle picked by name, for particles that have no type of their own.
type Named struct {
	particle

	// Bedrock is the particle effect Bedrock clients are shown, such as "minecraft:endrod". Bedrock
	// clients are shown nothing if it is empty.
	Bedrock string
	// Java is the particle type Java clients are shown, such as "end_rod". It must be a type
	// without options. If it is empty, Java clients are shown the closest to an effect of a converted
	// pack (javasession.RegisterParticles), and nothing for another name.
	Java string
	// JavaDust, if set, shows Java clients a dust particle of that colour instead, JavaSize times
	// the size of redstone dust.
	JavaDust color.RGBA
	JavaSize float32
}

// Legacy is a Bedrock legacy particle picked by its ParticleType id (packet.ParticleType*), shown with a
// LevelEvent, for particles that have no type of their own.
type Legacy struct {
	particle

	// Bedrock is the ParticleType Bedrock clients are shown, Data the event data sent with it.
	Bedrock, Data int32
	// Java is the particle type Java clients are shown, as in Named. Java clients are shown nothing if it is
	// empty.
	Java string
}

// Splash is a particle that shows up when a splash potion is splashed.
type Splash struct {
	particle

	// Colour is the colour that should be splashed.
	Colour color.RGBA
}

// Effect is a particle that shows up around an entity when it has effects on.
type Effect struct {
	particle

	// Colour is the colour of the particle.
	Colour color.RGBA
}

// EntityFlame is a particle shown when an entity is set on fire.
type EntityFlame struct{ particle }

// MobSpawnerSpawn is the burst of flames and smoke a monster spawner shows when it spawns a mob. Width and Height
// are the size of the mob, in blocks rounded up (Bedrock spreads the particles over it).
type MobSpawnerSpawn struct {
	particle
	Width, Height int
}
