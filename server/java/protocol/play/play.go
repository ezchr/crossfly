// Package play writes the bodies of the play (and configuration) packets whose layout differs
// between the protocol versions go-mcjava speaks: 26.4 (778), 26.3 (777) and 26.2 (776). A server
// writes every other packet once, in the newest layout, and lets the version package renumber it;
// for these it calls the writer here with the client's version.
//
// Values that hold registry ids (a particle, a sound) are written by the caller in the client
// version's ids, as for any other packet.
package play

import (
	"github.com/df-mc/dragonfly/server/java/protocol/version"
	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

// Since26_4 is the first protocol of the 26.4 layouts.
const Since26_4 = 778

func newest(v *version.Version) bool { return v == nil || v.Protocol >= Since26_4 }

// SpawnInfo is CommonPlayerSpawnInfo, the end of the login packet and the start of respawn.
type SpawnInfo struct {
	DimensionType    int32  // minecraft:dimension_type id
	Dimension        string // e.g. "minecraft:overworld"
	HashedSeed       int64  // 26.3 and older only
	GameMode         int32
	PreviousGameMode int32 // -1: none
	Debug            bool  // 26.3 and older only
	Flat             bool
	// The last death location, sent when DeathDimension is set.
	DeathDimension         string
	DeathX, DeathY, DeathZ int
	PortalCooldown         int32
	SeaLevel               int32
}

// WriteSpawnInfo writes s for a client of version v (nil: the newest). 26.4 dropped the hashed
// seed and the debug flag.
func WriteSpawnInfo(w *wire.Writer, v *version.Version, s *SpawnInfo) {
	w.VarInt(s.DimensionType)
	w.String(s.Dimension)
	if !newest(v) {
		w.Int64(s.HashedSeed)
	}
	w.VarInt(s.GameMode)
	w.VarInt(s.PreviousGameMode + 1) // optional: 0 none, else the id + 1
	if !newest(v) {
		w.Bool(s.Debug)
	}
	w.Bool(s.Flat)
	w.Bool(s.DeathDimension != "")
	if s.DeathDimension != "" {
		w.String(s.DeathDimension)
		w.Position(s.DeathX, s.DeathY, s.DeathZ)
	}
	w.VarInt(s.PortalCooldown)
	w.VarInt(s.SeaLevel)
}

// EntityPositionSync writes entity_position_sync with a straight (linear) path to x, y, z. 26.4
// added the head yaw after the pitch; older clients need a rotate_head for it.
func EntityPositionSync(w *wire.Writer, v *version.Version, id int32, x, y, z float64, yaw, pitch, headYaw float32, onGround bool) {
	w.VarInt(id)
	w.VarInt(0) // PositionPath.LINEAR
	w.Float64(x)
	w.Float64(y)
	w.Float64(z)
	w.Float32(yaw)
	w.Float32(pitch)
	if newest(v) {
		w.Float32(headYaw)
	}
	w.Bool(onGround)
}

// SyncHasHeadYaw reports whether entity_position_sync carries the head yaw for v's clients (26.4
// on); a server sends rotate_head to the others.
func SyncHasHeadYaw(v *version.Version) bool { return newest(v) }

// PathStep is a step of a stepped PositionPath or VecDelta: the ticks it takes and where it ends.
type PathStep struct {
	Ticks   int32
	X, Y, Z float64
}

// SteppedPath writes a stepped PositionPath (type 1) for entity_position_sync. startImmediately is
// sent to 26.4 clients only.
func SteppedPath(w *wire.Writer, v *version.Version, steps []PathStep, startImmediately bool) {
	w.VarInt(1)
	w.VarInt(int32(len(steps)))
	for _, s := range steps {
		w.Float64(s.X)
		w.Float64(s.Y)
		w.Float64(s.Z)
		w.VarInt(s.Ticks)
	}
	if newest(v) {
		w.Bool(startImmediately)
	}
}

// SteppedDeltaFlag writes what comes before the steps of a stepped VecDelta in move_entity: the
// startImmediately flag, in 26.4 only. A linear delta (the step count 0) is the same everywhere.
func SteppedDeltaFlag(w *wire.Writer, v *version.Version, startImmediately bool) {
	if newest(v) {
		w.Bool(startImmediately)
	}
}

// Explosion is the explode packet. Particle and Sound are encoded values (a ParticleOptions, a
// sound event holder) in the client version's ids, nil for none; BlockParticles is the encoded
// weighted list of block particles.
type Explosion struct {
	X, Y, Z    float64
	Radius     float32
	BlockCount int32
	// Knockback is the push given to the receiving player (26.3 and older only; 26.4 sends it in
	// add_entity_motion).
	Knockback      *[3]float64
	Particle       []byte
	Sound          []byte
	BlockParticles []byte
}

// Explode writes e for a client of version v. 26.4 dropped the knockback and the play-sound flag
// and made the particle and the sound optional; an older client gets no sound for a nil Sound
// (playSound false) and vanilla's explosion particle for a nil Particle.
func Explode(w *wire.Writer, v *version.Version, e *Explosion) {
	w.Float64(e.X)
	w.Float64(e.Y)
	w.Float64(e.Z)
	w.Float32(e.Radius)
	w.Int32(e.BlockCount)
	if newest(v) {
		w.Bool(e.Particle != nil)
		w.Raw(e.Particle)
		w.Bool(e.Sound != nil)
		w.Raw(e.Sound)
		w.Raw(e.BlockParticles)
		return
	}
	w.Bool(e.Knockback != nil)
	if e.Knockback != nil {
		w.Float64(e.Knockback[0])
		w.Float64(e.Knockback[1])
		w.Float64(e.Knockback[2])
	}
	if e.Particle != nil {
		w.Raw(e.Particle)
	} else {
		w.VarInt(v.BuiltinID("minecraft:particle_type", "minecraft:explosion")) // no data
	}
	if e.Sound != nil {
		w.Raw(e.Sound)
	} else {
		w.VarInt(1) // a holder by id; not played (playSound false)
	}
	w.Raw(e.BlockParticles)
	w.Bool(e.Sound != nil)
}

// AddEntityMotion writes add_entity_motion (26.4 on): an impulse added to the entity's motion.
// false: v has no such packet (send set_entity_motion with the summed motion instead).
func AddEntityMotion(w *wire.Writer, v *version.Version, id int32, x, y, z float64) bool {
	if !newest(v) {
		return false
	}
	w.VarInt(id)
	w.LpVec3(x, y, z)
	return true
}

// Transfer writes transfer (play or configuration). properties are sent to 26.4 clients only.
func Transfer(w *wire.Writer, v *version.Version, host string, port int32, properties map[string]string) {
	w.String(host)
	w.VarInt(port)
	if newest(v) {
		w.VarInt(int32(len(properties)))
		for k, val := range properties {
			w.String(k)
			w.String(val)
		}
	}
}

// player_action's actions, in the newest numbering.
const (
	PlayerActionStartDestroyBlock      int32 = 0
	PlayerActionChangeDestroyDirection int32 = 1 // 26.3 on
	PlayerActionAbortDestroyBlock      int32 = 2
	PlayerActionStopDestroyBlock       int32 = 3
	PlayerActionDropAllItems           int32 = 4
	PlayerActionDropItem               int32 = 5
	PlayerActionReleaseUseItem         int32 = 6
	PlayerActionCancelUseItem          int32 = 7 // 26.4 on: stopped using an item without releasing it
	PlayerActionSwapItemWithOffhand    int32 = 8
	PlayerActionStab                   int32 = 9
)

// PlayerAction turns the action number a client of version v sent in player_action into the
// newest numbering: 26.3 added change_destroy_direction at 1, 26.4 cancel_use_item at 7.
func PlayerAction(v *version.Version, action int32) int32 {
	if v == nil || action < 0 {
		return action
	}
	if v.Protocol < 777 && action >= 1 {
		action++
	}
	if v.Protocol < Since26_4 && action >= 7 {
		action++
	}
	return action
}

// Argument is a command argument parser a commands tree node can have.
type Argument uint8

const (
	ArgBool Argument = iota
	ArgDouble
	ArgInteger
	ArgWord   // one word
	ArgQuoted // a word or a quoted phrase
	ArgGreedy // the rest of the line
	ArgEntity // flags: 1 one entity, 2 players only
	ArgVec3
)

// argNames are the parsers' minecraft:command_argument_type keys: 26.4's, then 26.3's and 26.2's.
var argNames = [...][2]string{
	ArgBool:    {"minecraft:bool", "brigadier:bool"},
	ArgDouble:  {"minecraft:double", "brigadier:double"},
	ArgInteger: {"minecraft:integer", "brigadier:integer"},
	ArgWord:    {"minecraft:word", "brigadier:string"},
	ArgQuoted:  {"minecraft:quoted_string", "brigadier:string"},
	ArgGreedy:  {"minecraft:greedy_string", "brigadier:string"},
	ArgEntity:  {"minecraft:entity", "minecraft:entity"},
	ArgVec3:    {"minecraft:vec3", "minecraft:vec3"},
}

// WriteArgument writes an argument node's parser and its properties (after the node's name), for
// a client of version v. Numbers are written without bounds; flags are the entity flags.
//
// 26.4 made the argument types a registry of their own ("minecraft:word" and the other string
// kinds are types instead of a mode of brigadier:string) and gave vec3 a centring flag.
func WriteArgument(w *wire.Writer, v *version.Version, a Argument, flags byte) {
	if v == nil {
		v = version.Newest
	}
	name := argNames[a][1]
	if newest(v) {
		name = argNames[a][0]
	}
	w.VarInt(v.BuiltinID("minecraft:command_argument_type", name))
	switch a {
	case ArgDouble, ArgInteger:
		w.Byte(0) // no min, no max
	case ArgWord, ArgQuoted, ArgGreedy:
		if !newest(v) {
			w.VarInt(int32(a - ArgWord)) // StringType: word, quotable phrase, greedy phrase
		}
	case ArgEntity:
		w.Byte(flags)
	case ArgVec3:
		if newest(v) {
			w.Bool(true) // centre block coordinates typed without a fraction
		}
	}
}

// CommandsInConfiguration reports whether v's clients take the commands tree in the
// configuration phase too (26.4 on).
func CommandsInConfiguration(v *version.Version) bool { return newest(v) }

// WriteParser writes a parser given by its 26.3 command_argument_type key and its 26.3-layout
// properties, converted for v: 26.4 split brigadier:string into three types, gave vec3 an
// auto_center bool and renamed the brigadier types into minecraft. Use it for parsers the
// Argument enum lacks (float, block_pos, message, operation, angle, score_holder); their
// properties are written the same in every version.
func WriteParser(w *wire.Writer, v *version.Version, name263 string, props []byte) {
	if v == nil {
		v = version.Newest
	}
	if !newest(v) {
		w.VarInt(v.BuiltinID("minecraft:command_argument_type", name263))
		w.Raw(props)
		return
	}
	switch name263 {
	case "brigadier:string":
		mode := 0
		if len(props) > 0 {
			mode = int(props[0])
		}
		w.VarInt(v.BuiltinID("minecraft:command_argument_type", [...]string{"minecraft:word", "minecraft:quoted_string", "minecraft:greedy_string"}[mode%3]))
		return
	case "minecraft:vec3":
		w.VarInt(v.BuiltinID("minecraft:command_argument_type", name263))
		w.Bool(true)
		return
	}
	name := name263
	if len(name) > 10 && name[:10] == "brigadier:" {
		name = "minecraft:" + name[10:]
	}
	w.VarInt(v.BuiltinID("minecraft:command_argument_type", name))
	w.Raw(props)
}

// WriteAskServer writes a node suggestion type asking the server: 26.4 writes a
// command_suggestion_type id, older versions the identifier.
func WriteAskServer(w *wire.Writer, v *version.Version) {
	if newest(v) {
		w.VarInt(0) // minecraft:ask_server, no payload
		return
	}
	w.String("minecraft:ask_server")
}
