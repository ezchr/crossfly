package javasession

import (
	"fmt"
	"slices"
	"sync"

	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// Java entity data (set_entity_data) fields move between versions (26.4 gave Zombie a field
// that moved every ZombieVillager field up by one), and so do serializer ids. Every entry the
// session writes names its field here, by the class that declares it and the constant's name in
// it, and the index and serializer are looked up for the client's version (go-mcjava's tables).
// TestEntityDataFieldsExist checks every field below against every version.

// edField is a synched entity data field: the declaring class's simple name and the field name.
type edField struct{ class, field string }

var (
	edEntitySharedFlags       = edField{"Entity", "DATA_SHARED_FLAGS_ID"}
	edEntityCustomName        = edField{"Entity", "DATA_CUSTOM_NAME"}
	edEntityCustomNameVisible = edField{"Entity", "DATA_CUSTOM_NAME_VISIBLE"}
	edEntitySilent            = edField{"Entity", "DATA_SILENT"}
	edEntityNoGravity         = edField{"Entity", "DATA_NO_GRAVITY"}
	edEntityPose              = edField{"Entity", "DATA_POSE"}
	edEntityTicksFrozen       = edField{"Entity", "DATA_TICKS_FROZEN"}

	edLivingFlags           = edField{"LivingEntity", "DATA_LIVING_ENTITY_FLAGS"}
	edLivingHealth          = edField{"LivingEntity", "DATA_HEALTH_ID"}
	edLivingEffectParticles = edField{"LivingEntity", "DATA_EFFECT_PARTICLES"}
	edLivingEffectAmbience  = edField{"LivingEntity", "DATA_EFFECT_AMBIENCE_ID"}
	edLivingSleepingPos     = edField{"LivingEntity", "SLEEPING_POS_ID"}
	edLivingArrowCount      = edField{"LivingEntity", "DATA_ARROW_COUNT_ID"}
	edLivingStingerCount    = edField{"LivingEntity", "DATA_STINGER_COUNT_ID"}

	edMobFlags = edField{"Mob", "DATA_MOB_FLAGS_ID"}

	edAvatarMainHand   = edField{"Avatar", "DATA_PLAYER_MAIN_HAND"}
	edAvatarSkinParts  = edField{"Avatar", "DATA_PLAYER_MODE_CUSTOMISATION"}
	edPlayerAbsorption = edField{"Player", "DATA_PLAYER_ABSORPTION_ID"}
	edPlayerScore      = edField{"Player", "DATA_SCORE_ID"}

	edArmorStandFlags        = edField{"ArmorStand", "DATA_CLIENT_FLAGS"}
	edArmorStandHeadPose     = edField{"ArmorStand", "DATA_HEAD_POSE"}
	edArmorStandBodyPose     = edField{"ArmorStand", "DATA_BODY_POSE"}
	edArmorStandLeftArmPose  = edField{"ArmorStand", "DATA_LEFT_ARM_POSE"}
	edArmorStandRightArmPose = edField{"ArmorStand", "DATA_RIGHT_ARM_POSE"}
	edArmorStandLeftLegPose  = edField{"ArmorStand", "DATA_LEFT_LEG_POSE"}
	edArmorStandRightLegPose = edField{"ArmorStand", "DATA_RIGHT_LEG_POSE"}

	edDisplayInterpStart    = edField{"Display", "DATA_TRANSFORMATION_INTERPOLATION_START_DELTA_TICKS_ID"}
	edDisplayInterpDur      = edField{"Display", "DATA_TRANSFORMATION_INTERPOLATION_DURATION_ID"}
	edDisplayPosRotDur      = edField{"Display", "DATA_POS_ROT_INTERPOLATION_DURATION_ID"}
	edDisplayTranslation    = edField{"Display", "DATA_TRANSLATION_ID"}
	edDisplayScale          = edField{"Display", "DATA_SCALE_ID"}
	edDisplayLeftRotation   = edField{"Display", "DATA_LEFT_ROTATION_ID"}
	edDisplayRightRotation  = edField{"Display", "DATA_RIGHT_ROTATION_ID"}
	edDisplayBillboard      = edField{"Display", "DATA_BILLBOARD_RENDER_CONSTRAINTS_ID"}
	edDisplayBrightness     = edField{"Display", "DATA_BRIGHTNESS_OVERRIDE_ID"}
	edDisplayViewRange      = edField{"Display", "DATA_VIEW_RANGE_ID"}
	edDisplayShadowRadius   = edField{"Display", "DATA_SHADOW_RADIUS_ID"}
	edDisplayWidth          = edField{"Display", "DATA_WIDTH_ID"}
	edDisplayHeight         = edField{"Display", "DATA_HEIGHT_ID"}
	edDisplayGlowColour     = edField{"Display", "DATA_GLOW_COLOR_OVERRIDE_ID"}
	edBlockDisplayBlock     = edField{"BlockDisplay", "DATA_BLOCK_STATE_ID"}
	edItemDisplayItem       = edField{"ItemDisplay", "DATA_ITEM_STACK_ID"}
	edItemDisplayContext    = edField{"ItemDisplay", "DATA_ITEM_DISPLAY_ID"}
	edTextDisplayText       = edField{"TextDisplay", "DATA_TEXT_ID"}
	edTextDisplayLineWidth  = edField{"TextDisplay", "DATA_LINE_WIDTH_ID"}
	edTextDisplayBackground = edField{"TextDisplay", "DATA_BACKGROUND_COLOR_ID"}
	edTextDisplayOpacity    = edField{"TextDisplay", "DATA_TEXT_OPACITY_ID"}
	edTextDisplayFlags      = edField{"TextDisplay", "DATA_STYLE_FLAGS_ID"}

	edInteractionWidth    = edField{"Interaction", "DATA_WIDTH_ID"}
	edInteractionHeight   = edField{"Interaction", "DATA_HEIGHT_ID"}
	edInteractionResponse = edField{"Interaction", "DATA_RESPONSE_ID"}

	edItemFrameItem     = edField{"ItemFrame", "DATA_ITEM"}
	edItemFrameRotation = edField{"ItemFrame", "DATA_ROTATION"}

	edEndCrystalBeam       = edField{"EndCrystal", "DATA_BEAM_TARGET"}
	edEndCrystalShowBottom = edField{"EndCrystal", "DATA_SHOW_BOTTOM"}

	edFireworkItem     = edField{"FireworkRocketEntity", "DATA_ID_FIREWORKS_ITEM"}
	edFireworkAttached = edField{"FireworkRocketEntity", "DATA_ATTACHED_TO_TARGET"}

	edVehicleHurt     = edField{"VehicleEntity", "DATA_ID_HURT"}
	edVehicleHurtDir  = edField{"VehicleEntity", "DATA_ID_HURTDIR"}
	edVehicleDamage   = edField{"VehicleEntity", "DATA_ID_DAMAGE"}
	edBoatPaddleLeft  = edField{"AbstractBoat", "DATA_ID_PADDLE_LEFT"}
	edBoatPaddleRight = edField{"AbstractBoat", "DATA_ID_PADDLE_RIGHT"}

	edThrownItem     = edField{"ThrowableItemProjectile", "DATA_ITEM_STACK"}
	edItemEntityItem = edField{"ItemEntity", "DATA_ITEM"}

	edAgeableBaby              = edField{"AgeableMob", "DATA_BABY_ID"}
	edZombieBaby               = edField{"Zombie", "DATA_BABY_ID"}
	edZombieDrowned            = edField{"Zombie", "DATA_DROWNED_CONVERSION_ID"}
	edZombieVillagerConverting = edField{"ZombieVillager", "DATA_CONVERTING_ID"}
	edZombieVillagerData       = edField{"ZombieVillager", "DATA_VILLAGER_DATA"}
	edVillagerData             = edField{"Villager", "DATA_VILLAGER_DATA"}
	edTamableFlags             = edField{"TamableAnimal", "DATA_FLAGS_ID"}
	edHorseFlags               = edField{"AbstractHorse", "DATA_ID_FLAGS"}
	edChestedHorseChest        = edField{"AbstractChestedHorse", "DATA_ID_CHEST"}
	edHorseVariant             = edField{"Horse", "DATA_ID_TYPE_VARIANT"}
	edLlamaStrength            = edField{"Llama", "DATA_STRENGTH_ID"}
	edLlamaVariant             = edField{"Llama", "DATA_VARIANT_ID"}
	edCowVariant               = edField{"Cow", "DATA_VARIANT_ID"}
	edCowSound                 = edField{"Cow", "DATA_SOUND_VARIANT_ID"}
	edPigVariant               = edField{"Pig", "DATA_VARIANT_ID"}
	edPigSound                 = edField{"Pig", "DATA_SOUND_VARIANT_ID"}
	edChickenVariant           = edField{"Chicken", "DATA_VARIANT_ID"}
	edChickenSound             = edField{"Chicken", "DATA_SOUND_VARIANT_ID"}
	edSheepWool                = edField{"Sheep", "DATA_WOOL_ID"}
	edCopperGolemWeather       = edField{"CopperGolem", "DATA_WEATHER_STATE"}
	edCopperGolemState         = edField{"CopperGolem", "COPPER_GOLEM_STATE"}
	edFrogVariant              = edField{"Frog", "DATA_VARIANT_ID"}
	edCatVariant               = edField{"Cat", "DATA_VARIANT_ID"}
	edCatLying                 = edField{"Cat", "IS_LYING"}
	edCatRelax                 = edField{"Cat", "RELAX_STATE_ONE"}
	edCatCollar                = edField{"Cat", "DATA_COLLAR_COLOR"}
	edCatSound                 = edField{"Cat", "DATA_SOUND_VARIANT_ID"}
	edWolfInterested           = edField{"Wolf", "DATA_INTERESTED_ID"}
	edWolfCollar               = edField{"Wolf", "DATA_COLLAR_COLOR"}
	edWolfAnger                = edField{"Wolf", "DATA_ANGER_END_TIME"}
	edWolfVariant              = edField{"Wolf", "DATA_VARIANT_ID"}
	edWolfSound                = edField{"Wolf", "DATA_SOUND_VARIANT_ID"}
	edParrotVariant            = edField{"Parrot", "DATA_VARIANT_ID"}
	edRabbitType               = edField{"Rabbit", "DATA_TYPE_ID"}
	edMooshroomType            = edField{"MushroomCow", "DATA_TYPE"}
	edAxolotlVariant           = edField{"Axolotl", "DATA_VARIANT"}
	edAxolotlPlayingDead       = edField{"Axolotl", "DATA_PLAYING_DEAD"}
	edFoxType                  = edField{"Fox", "DATA_TYPE_ID"}
	edFoxFlags                 = edField{"Fox", "DATA_FLAGS_ID"}
	edPandaMainGene            = edField{"Panda", "MAIN_GENE_ID"}
	edPandaHiddenGene          = edField{"Panda", "HIDDEN_GENE_ID"}
	edPandaFlags               = edField{"Panda", "DATA_ID_FLAGS"}
	edTropicalFishVariant      = edField{"TropicalFish", "DATA_ID_TYPE_VARIANT"}
	edPufferfishPuff           = edField{"Pufferfish", "PUFF_STATE"}
	edSalmonType               = edField{"Salmon", "DATA_TYPE"}
	edSkeletonStray            = edField{"Skeleton", "DATA_STRAY_CONVERSION_ID"}
	edBoggedSheared            = edField{"Bogged", "DATA_SHEARED"}
	edCreeperSwell             = edField{"Creeper", "DATA_SWELL_DIR"}
	edCreeperPowered           = edField{"Creeper", "DATA_IS_POWERED"}
	edSnowGolemPumpkin         = edField{"SnowGolem", "DATA_PUMPKIN_ID"}
	edStriderSuffocating       = edField{"Strider", "DATA_SUFFOCATING"}
	edBeeAnger                 = edField{"Bee", "DATA_ANGER_END_TIME"}
	edZoglinBaby               = edField{"Zoglin", "DATA_BABY_ID"}
	edWitchUsing               = edField{"Witch", "DATA_USING_ITEM"}
	edFishingHooked            = edField{"FishingHook", "DATA_HOOKED_ENTITY"}
	edFishingBiting            = edField{"FishingHook", "DATA_BITING"}
	edWitherSkullDangerous     = edField{"WitherSkull", "DATA_DANGEROUS"}
	edPaintingVariant          = edField{"Painting", "DATA_PAINTING_VARIANT_ID"}
	edCubeSize                 = edField{"AbstractCubeMob", "ID_SIZE"}
	edSpiderFlags              = edField{"Spider", "DATA_FLAGS_ID"}
	edAllayDancing             = edField{"Allay", "DATA_DANCING"}
	edBatFlags                 = edField{"Bat", "DATA_ID_FLAGS"}
	edWitherTargetA            = edField{"WitherBoss", "DATA_TARGET_A"}
	edWitherTargetB            = edField{"WitherBoss", "DATA_TARGET_B"}
	edWitherTargetC            = edField{"WitherBoss", "DATA_TARGET_C"}
	edWitherInvulnerable       = edField{"WitherBoss", "DATA_ID_INV"}
	edDragonPhase              = edField{"EnderDragon", "DATA_PHASE"}
	edWardenAnger              = edField{"Warden", "CLIENT_ANGER_LEVEL"}
	edGhastCharging            = edField{"Ghast", "DATA_IS_CHARGING"}
	edBlazeFlags               = edField{"Blaze", "DATA_FLAGS_ID"}
	edEndermanCarry            = edField{"Enderman", "DATA_CARRY_STATE"}
	edEndermanCreepy           = edField{"Enderman", "DATA_CREEPY"}
	edGoatScreaming            = edField{"Goat", "DATA_IS_SCREAMING_GOAT"}
	edGoatLeftHorn             = edField{"Goat", "DATA_HAS_LEFT_HORN"}
	edGoatRightHorn            = edField{"Goat", "DATA_HAS_RIGHT_HORN"}
	edPhantomSize              = edField{"Phantom", "ID_SIZE"}
	edGuardianMoving           = edField{"Guardian", "DATA_ID_MOVING"}
	edGuardianTarget           = edField{"Guardian", "DATA_ID_ATTACK_TARGET"}
	edVexFlags                 = edField{"Vex", "DATA_FLAGS_ID"}
	edPolarBearStanding        = edField{"PolarBear", "DATA_STANDING_ID"}
	edCamelDash                = edField{"Camel", "DASH"}
	edCamelLastPoseTick        = edField{"Camel", "LAST_POSE_CHANGE_TICK"}
	edNautilusDash             = edField{"AbstractNautilus", "DASH"}
	edPillagerCharging         = edField{"Pillager", "IS_CHARGING_CROSSBOW"}
	edRaiderCelebrating        = edField{"Raider", "IS_CELEBRATING"}
	edPiglinBaby               = edField{"Piglin", "DATA_BABY_ID"}
	edPiglinCharging           = edField{"Piglin", "DATA_IS_CHARGING_CROSSBOW"}
	edPiglinDancing            = edField{"Piglin", "DATA_IS_DANCING"}
	edShulkerFace              = edField{"Shulker", "DATA_ATTACH_FACE_ID"}
	edShulkerPeek              = edField{"Shulker", "DATA_PEEK_ID"}
	edShulkerColour            = edField{"Shulker", "DATA_COLOR_ID"}
	edSpellcasterSpell         = edField{"SpellcasterIllager", "DATA_SPELL_CASTING_ID"}
	edSnifferState             = edField{"Sniffer", "DATA_STATE"}
	edArmadilloState           = edField{"Armadillo", "ARMADILLO_STATE"}
	edHappyGhastStaysStill     = edField{"HappyGhast", "STAYS_STILL"}
	edCreakingCanMove          = edField{"Creaking", "CAN_MOVE"}
	edCreakingActive           = edField{"Creaking", "IS_ACTIVE"}
	edCreakingTearingDown      = edField{"Creaking", "IS_TEARING_DOWN"}
)

// versionedFields are fields only some versions have: a client of a version without one gets
// nothing for it (a stand-in entity is shown instead).
var versionedFields = []edField{
	edCushionColour,
}

var edCushionColour = edField{"Cushion", "DATA_COLOR"}

// edStrict makes a refused field panic (the tests); a server skips it, which keeps the client
// connected (data of a class the entity is not drops it: "Invalid entity data item type").
var edStrict bool

// lookupField is f's index and serializer for an entity of Java type typ ("minecraft:slime"; ""
// unknown) in version v (nil: the newest). ok is false when v has no f, or typ is known and f's
// class is not one of typ's classes in v.
func lookupField(v *version.Version, typ string, f edField) (index byte, ser int32, ok bool) {
	if v == nil {
		v = version.Newest
	}
	if typ == "" {
		index, ser, ok = v.EntityDataField(f.class, f.field)
	} else {
		index, ser, ok = v.EntityDataFieldFor(typ, f.class, f.field)
	}
	if !ok && edStrict && (typ == "" || v.EntityTypeClasses(typ) != nil) && !isVersioned(f) {
		panic(fmt.Sprintf("javasession: entity data %s.%s refused for %q in %s (classes %v)", f.class, f.field, typ, v.Name, v.EntityTypeClasses(typ)))
	}
	return index, ser, ok
}

func isVersioned(f edField) bool { return slices.Contains(versionedFields, f) }

// dataHead writes the index and serializer of f for an entity of Java type typ ("" unknown) and
// reports whether it did; false: the entity has no such field for this client, and its value must
// not be written either.
func dataHead(w *wire.Writer, v *version.Version, typ string, f edField) bool {
	i, ser, ok := lookupField(v, typ, f)
	if !ok {
		return false
	}
	w.Byte(i)
	w.VarInt(ser)
	return true
}

// dataEntry writes the index and serializer of f in the set_entity_data body w, whose entity (the
// id w starts with) has the Java type this client was sent for it; false: that entity has no f
// (write no value).
func (s *Session) dataEntry(w *wire.Writer, f edField) bool {
	return dataHead(w, s.ver, s.sentTypeOf(w.B), f)
}

// dataIndex is the index of f for v's clients (nil: the newest), -1 when v has none.
func dataIndex(v *version.Version, f edField) int32 {
	if v == nil {
		v = version.Newest
	}
	return v.EntityDataIndex(f.class, f.field)
}

// mobData collects set_entity_data entries for an entity of Java type typ ("" unknown) for a
// client of version v (nil: the newest).
type mobData struct {
	w   *wire.Writer
	v   *version.Version
	typ string
	n   int
}

// head writes f's index and serializer; false: the entity has no f for this client (write no value).
func (d *mobData) head(f edField) bool {
	if !dataHead(d.w, d.v, d.typ, f) {
		return false
	}
	d.n++
	return true
}
func (d *mobData) byteVal(f edField, v byte) {
	if d.head(f) {
		d.w.Byte(v)
	}
}

func (d *mobData) boolean(f edField, v bool) {
	if d.head(f) {
		d.w.Bool(v)
	}
}

func (d *mobData) varInt(f edField, v int32) {
	if d.head(f) {
		d.w.VarInt(v)
	}
}

func (d *mobData) long(f edField, v int64) {
	if d.head(f) {
		d.w.VarLong(v)
	}
}

func (d *mobData) float(f edField, v float32) {
	if d.head(f) {
		d.w.Float32(v)
	}
}

// holder writes a registry holder (a VarInt id); an unknown entry (id < 0) is not written, and
// the client keeps its default.
func (d *mobData) holder(f edField, id int32) {
	if id >= 0 && d.head(f) {
		d.w.VarInt(id)
	}
}

// entityTypeNames maps a version's entity_type ids to their names, for the types it has.
var entityTypeNames sync.Map // *version.Version -> map[int32]string

func entityTypeName(v *version.Version, id int32) string {
	if m, ok := entityTypeNames.Load(v); ok {
		return m.(map[int32]string)[id]
	}
	m := map[int32]string{}
	for name := range v778.Builtin["minecraft:entity_type"] {
		if v.EntityTypeClasses(name) != nil {
			m[v.BuiltinID("minecraft:entity_type", name)] = name
		}
	}
	entityTypeNames.Store(v, m)
	return m[id]
}

// noteSent records the Java type of every entity an add_entity tells the client of (id, UUID,
// type), so that its entity data is checked against that type (a stand-in's, not the entity's).
func (s *Session) noteSent(id int32, b []byte) {
	if id != v778.ClientboundPlayAddEntity {
		return
	}
	r := wire.NewReader(b)
	eid := r.VarInt()
	r.UUID()
	typ := r.VarInt()
	if r.Err != nil {
		return
	}
	name := entityTypeName(s.ver, typ)
	s.sentMu.Lock()
	if s.sentTypes == nil {
		s.sentTypes = map[int32]string{}
	}
	s.sentTypes[eid] = name
	s.sentMu.Unlock()
}

// sentTypeOf is the Java type sent for the entity whose id body starts with ("" unknown).
func (s *Session) sentTypeOf(body []byte) string {
	r := wire.NewReader(body)
	id := r.VarInt()
	if r.Err != nil {
		return ""
	}
	return s.sentType(id)
}

// sentType is the Java type this client was sent for entity id ("" unknown).
func (s *Session) sentType(id int32) string {
	if id == selfEntityID {
		return "minecraft:player"
	}
	s.sentMu.Lock()
	defer s.sentMu.Unlock()
	return s.sentTypes[id]
}

// sentIs reports whether the Java type sent for entity id is of class (an unknown type is taken
// to be: the lookups then skip what it is not).
func (s *Session) sentIs(id int32, class string) bool {
	typ := s.sentType(id)
	return typ == "" || s.ver.EntityTypeHasClass(typ, class)
}
