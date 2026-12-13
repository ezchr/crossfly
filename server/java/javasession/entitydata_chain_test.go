package javasession

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"testing"

	v778 "github.com/ezchr/go-mcjava/v778"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// TestMain runs every test with edStrict: an entity data field of a class the entity's Java type
// is not panics instead of being skipped.
func TestMain(m *testing.M) {
	edStrict = true
	os.Exit(m.Run())
}

// fullMob is a fakeMob with every Bedrock actor flag set and the actor data and properties the
// Java mob data reads, so that a mob kind writes every field it can.
type fullMob struct {
	*fakeMob
	data map[uint32]any
}

func (m *fullMob) ExtraActorData() map[uint32]any { return m.data }
func (m *fullMob) ExtraActorFlags() [3]uint64     { return [3]uint64{^uint64(0), ^uint64(0), ^uint64(0)} }

func newFullMob(name string) *fullMob {
	f := newFakeMob(name).with(func(m *fakeMob) {
		m.baby, m.sheared, m.saddled, m.chested, m.tamed, m.sitting = true, true, true, true, true, true
		m.charged, m.ignited, m.climbing, m.shaking, m.convert, m.angry = true, true, true, true, true, true
		m.aggro, m.using, m.sneaking = true, true, true
		m.variant, m.mark, m.colour, m.colour2, m.tier = 1, 1, 1, 1, 1
		m.scale = 1.5
		m.motive = "Kebab"
		m.props = map[string]any{
			"minecraft:armadillo_state": "rolled_up", "minecraft:chest_interaction": "take",
			"minecraft:climate_variant": "warm", "minecraft:creaking_state": "hostile_observed",
			"minecraft:oxidation_level": "exposed", "minecraft:sound_variant": "classic",
		}
	})
	return &fullMob{fakeMob: f, data: map[uint32]any{
		protocol.EntityDataKeyAttachFace: byte(1), protocol.EntityDataKeyPeekID: int32(30),
		protocol.EntityDataKeyGoatHornCount: int32(1), protocol.EntityDataKeyInvulnerableTicks: int32(5),
		protocol.EntityDataKeyDataSpellCastingColor: int32(1), protocol.EntityDataKeyStrength: int32(3),
	}}
}

// TestMobDataFitsTypeChain sends every mob kind's data, with every field it can write, for each
// client version as the Java type that version is sent (a stand-in where it lacks the type), and
// fails on any field whose class is not one of that type's classes there: the client would drop
// the connection ("Invalid entity data item type").
func TestMobDataFitsTypeChain(t *testing.T) {
	names := make([]string, 0, len(mobKinds))
	for n := range mobKinds {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, v := range version.All {
		s := mobTestSession()
		s.ver = v
		for _, name := range names {
			newest, ok := v778.Builtin["minecraft:entity_type"][name]
			if !ok {
				t.Errorf("mob kind %s is no entity type", name)
				continue
			}
			sent := entityTypeName(v, s.clientEntityType(newest))
			if sent == "" {
				continue // not shown to this version
			}
			bedrock := name
			switch name {
			case "minecraft:villager":
				bedrock = "minecraft:villager_v2"
			case "minecraft:zombie_villager":
				bedrock = "minecraft:zombie_villager_v2"
			}
			var w wire.Writer
			d := mobData{w: &w, v: v, typ: sent}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s: %s sent as %s: %v", v.Name, name, sent, r)
					}
				}()
				s.writeMobData(&d, mobKinds[name], newFullMob(name), bedrock)
			}()
			if d.n == 0 && !mobKinds[name].notMob {
				t.Errorf("%s: %s wrote no data", v.Name, name)
			}
		}
	}
}

// TestFieldRefusedOutsideChain: the lookup refuses a field of a class the type is not.
func TestFieldRefusedOutsideChain(t *testing.T) {
	edStrict = false
	defer func() { edStrict = true }()
	var w wire.Writer
	if dataHead(&w, version.Newest, "minecraft:pig", edZombieBaby) || len(w.B) != 0 {
		t.Error("zombie data accepted for a pig")
	}
	if !dataHead(&w, version.Newest, "minecraft:husk", edZombieBaby) {
		t.Error("zombie data refused for a husk")
	}
	if !slices.Contains(version.Newest.EntityTypeClasses("minecraft:slime"), "ageablemob") {
		t.Error(fmt.Sprint("slime classes ", version.Newest.EntityTypeClasses("minecraft:slime")))
	}
}
