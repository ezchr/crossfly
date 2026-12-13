package v778

// Entity data (set_entity_data) and player_command numbers of this protocol (26.4). They change
// between versions, so a bridge or server names them here instead of using bare numbers.

// Entity data serializer ids: the type of a value in set_entity_data.
const (
	SerializerByte                int32 = 0
	SerializerInt                 int32 = 1 // VarInt
	SerializerLong                int32 = 2
	SerializerFloat               int32 = 3
	SerializerOptionalComponent   int32 = 6
	SerializerItemStack           int32 = 7
	SerializerBool                int32 = 8
	SerializerRotations           int32 = 9
	SerializerOptionalBlockPos    int32 = 11
	SerializerDirection           int32 = 12
	SerializerOptionalBlockState  int32 = 15
	SerializerVillagerData        int32 = 18
	SerializerOptionalUnsignedInt int32 = 19 // VarInt: 0 absent, else value+1
	SerializerPose                int32 = 20
	SerializerCatVariant          int32 = 21
	SerializerWolfVariant         int32 = 25
	SerializerFrogVariant         int32 = 27
	SerializerPaintingVariant     int32 = 34
)

// Entity data indexes every entity has.
const (
	DataSharedFlags       byte = 0 // byte: SharedFlag*
	DataAirSupply         byte = 1
	DataCustomName        byte = 2
	DataCustomNameVisible byte = 3
	DataSilent            byte = 4
	DataNoGravity         byte = 5
	DataPose              byte = 6 // Pose*
	DataTicksFrozen       byte = 7
)

// Bits of DataSharedFlags. A client starts an elytra glide itself (player_command
// PlayerCommandStartFallFlying) but only the server's data ends it: a server must clear
// SharedFlagFallFlying when the glide ends (landing, water), or the client glides on the ground.
const (
	SharedFlagOnFire     byte = 0x01
	SharedFlagCrouching  byte = 0x02
	SharedFlagSprinting  byte = 0x08
	SharedFlagSwimming   byte = 0x10
	SharedFlagInvisible  byte = 0x20
	SharedFlagGlowing    byte = 0x40
	SharedFlagFallFlying byte = 0x80
)

// Pose values (DataPose).
const (
	PoseStanding   int32 = 0
	PoseFallFlying int32 = 1
	PoseSleeping   int32 = 2
	PoseSwimming   int32 = 3
	PoseCrouching  int32 = 5
	PoseRoaring    int32 = 11
	PoseSniffing   int32 = 12
	PoseEmerging   int32 = 13
	PoseDigging    int32 = 14
)

// Firework rocket entity data. A rocket attached to a gliding entity boosts it every tick
// (vel += look*0.1 + (look*1.5 - vel)*0.5) until the rocket is removed.
const (
	DataFireworkItem        byte = 8  // item stack
	DataFireworkAttached    byte = 9  // optional unsigned int: the entity id it boosts
	DataFireworkShotAtAngle byte = 10 // bool: fired from a crossbow
)

// player_command actions (ServerboundPlayPlayerCommand).
const (
	PlayerCommandStopSleeping    int32 = 0
	PlayerCommandStartSprinting  int32 = 1
	PlayerCommandStopSprinting   int32 = 2
	PlayerCommandStartRidingJump int32 = 3
	PlayerCommandStopRidingJump  int32 = 4
	PlayerCommandOpenInventory   int32 = 5
	PlayerCommandStartFallFlying int32 = 6
)
