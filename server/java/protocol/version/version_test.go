package version

import (
	"testing"

	v776 "github.com/df-mc/dragonfly/server/java/protocol/v776"
	v777 "github.com/df-mc/dragonfly/server/java/protocol/v777"
	v778 "github.com/df-mc/dragonfly/server/java/protocol/v778"
)

func TestV776Packets(t *testing.T) {
	cb := map[int32]int32{
		v778.ClientboundPlayLogin:               v776.ClientboundPlayLogin,
		v778.ClientboundPlayAddEntity:           v776.ClientboundPlayAddEntity,
		v778.ClientboundPlayLevelChunkWithLight: v776.ClientboundPlayLevelChunkWithLight,
		v778.ClientboundPlaySetTime:             v776.ClientboundPlaySetTime,
		v778.ClientboundPlayKeepAlive:           v776.ClientboundPlayKeepAlive,
		v778.ClientboundPlayDisconnect:          v776.ClientboundPlayDisconnect,
		v778.ClientboundPlayContainerSetContent: v776.ClientboundPlayContainerSetContent,
		v778.ClientboundPlaySwingAnimation:      -1,
		v778.ClientboundPlayPlayerInfoUpdate:    v776.ClientboundPlayPlayerInfoUpdate,
		v778.ClientboundPlayForgetLevelChunk:    v776.ClientboundPlayForgetLevelChunk,
		v778.ClientboundPlaySystemChat:          v776.ClientboundPlaySystemChat,
	}
	for n, o := range cb {
		if got := V776.ClientboundPlay(n); got != o {
			t.Errorf("clientbound %#x: got %#x, want %#x", n, got, o)
		}
	}
	sb := map[int32]int32{
		v776.ServerboundPlayMovePlayerPos:  v778.ServerboundPlayMovePlayerPos,
		v776.ServerboundPlayUseItemOn:      v778.ServerboundPlayUseItemOn,
		v776.ServerboundPlayKeepAlive:      v778.ServerboundPlayKeepAlive,
		v776.ServerboundPlayContainerClick: v778.ServerboundPlayContainerClick,
		v776.ServerboundPlayChat:           v778.ServerboundPlayChat,
		v776.ServerboundPlaySwing:          -1,
		v776.ServerboundPlayInteract:       v778.ServerboundPlayInteract,
	}
	for o, n := range sb {
		if got := V776.ServerboundPlay(o); got != n {
			t.Errorf("serverbound %#x: got %#x, want %#x", o, got, n)
		}
	}
	if V776.ClientboundConfig(v778.ClientboundConfigurationFinishConfiguration) != v776.ClientboundConfigurationFinishConfiguration {
		t.Error("finish_configuration")
	}
	if Newest.ClientboundPlay(v778.ClientboundPlaySwingAnimation) != v778.ClientboundPlaySwingAnimation {
		t.Error("newest must not remap")
	}
}

func TestV776Registries(t *testing.T) {
	for _, c := range []struct{ reg, name string }{
		{"minecraft:item", "minecraft:diamond_sword"},
		{"minecraft:entity_type", "minecraft:zombie"},
		{"minecraft:sound_event", "minecraft:entity.player.hurt"},
		{"minecraft:particle_type", "minecraft:crit"},
		{"minecraft:menu", "minecraft:generic_9x3"},
	} {
		n, o := Newest.BuiltinID(c.reg, c.name), V776.BuiltinID(c.reg, c.name)
		if n < 0 || o < 0 || V776.Builtin(c.reg, n) != o {
			t.Errorf("%s %s: newest %d, 26.2 %d, mapped %d", c.reg, c.name, n, o, V776.Builtin(c.reg, n))
		}
	}
	// New content gets a stand-in.
	if V776.Builtin("minecraft:item", Newest.BuiltinID("minecraft:item", "minecraft:poplar_planks")) != V776.BuiltinID("minecraft:item", "minecraft:birch_planks") {
		t.Error("poplar planks should be birch planks")
	}
	if V776.Builtin("minecraft:item", Newest.BuiltinID("minecraft:item", "minecraft:red_wool_slab")) != V776.BuiltinID("minecraft:item", "minecraft:red_wool") {
		t.Error("red wool slab item should be red wool")
	}
	for _, c := range []struct{ reg, name string }{
		{"minecraft:worldgen/biome", "minecraft:plains"},
		{"minecraft:dimension_type", "minecraft:the_nether"},
		{"minecraft:damage_type", "minecraft:generic"},
	} {
		n, o := Newest.RegistryID(c.reg, c.name), V776.RegistryID(c.reg, c.name)
		if n < 0 || o < 0 || V776.Synced(c.reg, n) != o {
			t.Errorf("%s %s: newest %d, 26.2 %d, mapped %d", c.reg, c.name, n, o, V776.Synced(c.reg, n))
		}
	}
	if V776.BlockState(0) != 0 || V776.BlockState(1) != 1 {
		t.Error("air and stone keep their ids")
	}
	if len(V776.Configuration()) == 0 {
		t.Error("no configuration")
	}
	t.Logf("26.2: %d block states, %d biomes; 26.3: %d biomes", V776.BlockStates, V776.Biomes, Newest.Biomes)
}

func TestV777Packets(t *testing.T) {
	cb := map[int32]int32{
		v778.ClientboundPlayLogin:               v777.ClientboundPlayLogin,
		v778.ClientboundPlayAddEntity:           v777.ClientboundPlayAddEntity,
		v778.ClientboundPlayLevelChunkWithLight: v777.ClientboundPlayLevelChunkWithLight,
		v778.ClientboundPlaySwingAnimation:      v777.ClientboundPlaySwingAnimation,
		v778.ClientboundPlaySystemChat:          v777.ClientboundPlaySystemChat,
		v778.ClientboundPlayAddEntityMotion:     -1,
	}
	for n, o := range cb {
		if got := V777.ClientboundPlay(n); got != o {
			t.Errorf("clientbound %#x: got %#x, want %#x", n, got, o)
		}
	}
	sb := map[int32]int32{
		v777.ServerboundPlayMovePlayerPos: v778.ServerboundPlayMovePlayerPos,
		v777.ServerboundPlayUseItemOn:     v778.ServerboundPlayUseItemOn,
	}
	for o, n := range sb {
		if got := V777.ServerboundPlay(o); got != n {
			t.Errorf("serverbound %#x: got %#x, want %#x", o, got, n)
		}
	}
}

func TestV777Registries(t *testing.T) {
	for _, c := range [][3]string{
		{"minecraft:item", "minecraft:packed_ice_bricks", "minecraft:packed_ice"},
		{"minecraft:item", "minecraft:frostbite_spawn_egg", "minecraft:stray_spawn_egg"},
		{"minecraft:entity_type", "minecraft:frostbite", "minecraft:stray"},
		{"minecraft:item", "minecraft:diamond_sword", "minecraft:diamond_sword"},
	} {
		if got, want := V777.Builtin(c[0], Newest.BuiltinID(c[0], c[1])), V777.BuiltinID(c[0], c[2]); got != want || want < 0 {
			t.Errorf("%s %s: got %d, want %s (%d)", c[0], c[1], got, c[2], want)
		}
	}
	if len(V777.Configuration()) == 0 || len(V777.FullRegistryData()) == 0 {
		t.Error("no configuration")
	}
}
