package world

import (
	"encoding/binary"
	"slices"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// biomeDefinitionList holds the values returned by BiomeDefinitions.
type biomeDefinitionList struct {
	definitions []protocol.BiomeDefinition
	strings     []string
}

// finaliseBiomeRegistry is called after all vanilla biomes have been registered.
// It sets maxVanillaID to the highest ID found among them.
// noinspection GoUnusedFunction
//
//lint:ignore U1000 Function is used through compiler directives.
func finaliseBiomeRegistry() {
	biomesMu.Lock()
	defer biomesMu.Unlock()
	r := loadBiomes()
	maxID := r.maxVanillaID
	for id := range r.byID {
		maxID = max(maxID, id)
	}
	biomes.Store(newBiomeRegistry(r.byID, r.byName, maxID))
}

// BiomeDefinitions returns the list of biome definitions along with the associated StringList. The biomes are
// only encoded again after a new one was registered. The slices returned are copies and may be modified.
func BiomeDefinitions() ([]protocol.BiomeDefinition, []string) {
	list := loadBiomes().definitions()
	definitions := slices.Clone(list.definitions)
	for i := range definitions {
		tags, _ := definitions[i].Tags.Value()
		definitions[i].Tags = protocol.Option(slices.Clone(tags))
	}
	return definitions, slices.Clone(list.strings)
}

// encodeDefinitions encodes all biomes of the registry. Biomes with an ID higher than maxVanillaID are sent as
// custom biomes.
func (r *biomeRegistry) encodeDefinitions() *biomeDefinitionList {
	var (
		internedStrings     []string
		internedStringIndex = make(map[string]int)
	)

	intern := func(s string) int {
		if index, exists := internedStringIndex[s]; exists {
			return index
		}
		index := len(internedStrings)
		internedStrings = append(internedStrings, s)
		internedStringIndex[s] = index
		return index
	}

	ids := make([]int, 0, len(r.byID))
	for id := range r.byID {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, id := range ids {
		intern(r.byID[id].String())
	}

	encodedBiomes := make([]protocol.BiomeDefinition, 0, len(r.byID))
	for _, id := range ids {
		b := r.byID[id]
		nameIndex := intern(b.String())
		tags := b.Tags()
		tagIndices := make([]uint16, len(tags))
		for i, tag := range tags {
			tagIndices[i] = uint16(intern(tag))
		}

		var biomeID int16 = -1
		if id > r.maxVanillaID {
			biomeID = int16(id)
		}

		def := protocol.BiomeDefinition{
			NameIndex:   int16(nameIndex),
			BiomeID:     biomeID,
			Temperature: float32(b.Temperature()),
			Downfall:    float32(b.Rainfall()),
			Depth:       float32(b.Depth()),
			Scale:       float32(b.Scale()),
			MapWaterColour: int32(binary.BigEndian.Uint32([]byte{
				b.WaterColour().A,
				b.WaterColour().R,
				b.WaterColour().G,
				b.WaterColour().B,
			})),
			Rain: b.Rainfall() > 0,
			Tags: protocol.Option[[]uint16](tagIndices),
		}

		encodedBiomes = append(encodedBiomes, def)
	}

	return &biomeDefinitionList{definitions: encodedBiomes, strings: internedStrings}
}
