package world

import (
	"image/color"
	"maps"
	"sync"
	"sync/atomic"
)

// Biome is a region in a world with distinct geographical features, flora, temperatures, humidity ratings,
// and sky, water, grass and foliage colours.
type Biome interface {
	// Temperature returns the temperature of the biome.
	Temperature() float64
	// Rainfall returns the rainfall of the biome.
	Rainfall() float64
	// Depth returns the depth of the biome.
	Depth() float64
	// Scale returns the scale of the biome.
	Scale() float64
	// WaterColour returns the water colour of the biome.
	WaterColour() color.RGBA
	// Tags returns the tags for the biome.
	Tags() []string
	// String returns the biome name as a string.
	String() string
	// EncodeBiome encodes the biome into an int value that is used to identify the biome over the network.
	EncodeBiome() int
}

// biomeRegistry holds all registered biomes. It is never modified: registering a biome replaces it, so that
// looking up a biome needs no lock.
type biomeRegistry struct {
	byID   map[int]Biome
	byName map[string]Biome
	// maxVanillaID is the highest ID used by vanilla biomes.
	maxVanillaID int
	// definitions encodes the biomes on the first call and returns the same list after that.
	definitions func() *biomeDefinitionList
}

var (
	// biomesMu is held while replacing biomes.
	biomesMu sync.Mutex
	// biomes holds the current biomeRegistry, or nil if no biome was registered yet.
	biomes atomic.Pointer[biomeRegistry]
)

// loadBiomes returns the current biomeRegistry.
func loadBiomes() *biomeRegistry {
	if r := biomes.Load(); r != nil {
		return r
	}
	return newBiomeRegistry(nil, nil, 0)
}

// newBiomeRegistry returns a biomeRegistry holding the biomes passed.
func newBiomeRegistry(byID map[int]Biome, byName map[string]Biome, maxVanillaID int) *biomeRegistry {
	r := &biomeRegistry{byID: byID, byName: byName, maxVanillaID: maxVanillaID}
	r.definitions = sync.OnceValue(r.encodeDefinitions)
	return r
}

// RegisterBiome registers a biome to the map so that it can be saved and loaded with the world.
func RegisterBiome(b Biome) {
	id, name := b.EncodeBiome(), b.String()

	biomesMu.Lock()
	defer biomesMu.Unlock()
	r := loadBiomes()
	if _, ok := r.byID[id]; ok {
		panic("cannot register the same biome (" + name + ") twice")
	}
	byID, byName := make(map[int]Biome, len(r.byID)+1), make(map[string]Biome, len(r.byName)+1)
	maps.Copy(byID, r.byID)
	maps.Copy(byName, r.byName)
	byID[id], byName[name] = b, b
	biomes.Store(newBiomeRegistry(byID, byName, r.maxVanillaID))
}

// BiomeByID looks up a biome by the ID and returns it if found.
func BiomeByID(id int) (Biome, bool) {
	e, ok := loadBiomes().byID[id]
	return e, ok
}

// BiomeByName looks up a biome by the name and returns it if found.
func BiomeByName(name string) (Biome, bool) {
	e, ok := loadBiomes().byName[name]
	return e, ok
}

// Biomes returns a slice of all registered biomes.
func Biomes() []Biome {
	byID := loadBiomes().byID
	bs := make([]Biome, 0, len(byID))
	for _, b := range byID {
		bs = append(bs, b)
	}
	return bs
}

// ocean returns the ocean biome, or an unknown biome if no biome is registered.
func ocean() Biome {
	if o, ok := BiomeByID(0); ok {
		return o
	}
	return unknownBiome{}
}

// unknownBiome is returned in place of a Biome that is not registered. It encodes back to the ID it was read from.
type unknownBiome struct {
	id int
}

func (unknownBiome) Temperature() float64    { return 0.5 }
func (unknownBiome) Rainfall() float64       { return 0 }
func (unknownBiome) Depth() float64          { return 0.1 }
func (unknownBiome) Scale() float64          { return 0.1 }
func (unknownBiome) WaterColour() color.RGBA { return color.RGBA{R: 0x44, G: 0xaf, B: 0xf5, A: 0xff} }
func (unknownBiome) Tags() []string          { return nil }
func (unknownBiome) String() string          { return "unknown" }
func (b unknownBiome) EncodeBiome() int      { return b.id }
