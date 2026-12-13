package javasession

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/java/javamap"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// readHead reads the count and item id an encoded stack starts with.
func readHead(t *testing.T, b []byte) (count, id int32) {
	t.Helper()
	r := wire.NewReader(b)
	count, id = r.VarInt(), r.VarInt()
	if r.Err != nil {
		t.Fatalf("read stack head: %v", r.Err)
	}
	return count, id
}

// The item ids reaching the wire are each client's own: javamap holds 26.4 ids and the stack is
// remapped per version when written. Checked by name against go-mcjava's per-version registries.
func TestItemIDsPerVersion(t *testing.T) {
	for _, v := range version.All {
		p := jitem.For(v)
		for _, c := range []struct {
			ds   item.Stack
			name string
		}{
			{item.NewStack(item.Helmet{Tier: item.ArmourTierNetherite{}}, 1), "minecraft:netherite_helmet"},
			{item.NewStack(item.Helmet{Tier: item.ArmourTierDiamond{}}, 1), "minecraft:diamond_helmet"},
		} {
			var js jitem.Stack
			javaStack(c.ds, &js)
			var w wire.Writer
			js.EncodeFor(&w, p)
			_, id := readHead(t, w.B)
			if want := v.BuiltinID("minecraft:item", c.name); id != want {
				t.Errorf("%d: %s encoded as %d, want %d", v.Protocol, c.name, id, want)
			}
		}
		if got, want := p.Item(javamap.JavaItemBarrier), v.BuiltinID("minecraft:item", "minecraft:barrier"); got != want {
			t.Errorf("%d: barrier is %d, want %d", v.Protocol, got, want)
		}
	}
	if got := version.Newest.BuiltinID("minecraft:item", "minecraft:barrier"); got != javamap.JavaItemBarrier {
		t.Errorf("javamap barrier %d is not 26.4's %d: items_gen.go is from another version", javamap.JavaItemBarrier, got)
	}
}

// A custom (add-on) armour item reaches every client version as its base item with the
// item_model and equippable components, under that version's data component type ids.
func TestCustomArmourPerVersion(t *testing.T) {
	const name = "test:demonic_helmet"
	if err := RegisterCustomItem(name, CustomItem{Base: "minecraft:diamond_helmet", Model: "test:demonic_helmet",
		Name: "Demonic Helmet", Wear: true, Slot: jitem.EquipSlotHead}); err != nil {
		t.Fatal(err)
	}
	var js jitem.Stack
	js.Reset()
	js.Count = 1
	if !applyCustomItem(name, &js) {
		t.Fatal("custom item not applied")
	}
	for _, v := range version.All {
		p := jitem.For(v)
		var w wire.Writer
		js.EncodeFor(&w, p)
		_, id := readHead(t, w.B)
		if want := v.BuiltinID("minecraft:item", "minecraft:diamond_helmet"); id != want {
			t.Errorf("%d: base item %d, want diamond_helmet %d", v.Protocol, id, want)
		}
		var back jitem.Stack
		back.DecodeFor(wire.NewReader(w.B), p)
		if back.ItemModel != "test:demonic_helmet" || !back.Has(jitem.CompItemModel) {
			t.Errorf("%d: item_model lost: %q", v.Protocol, back.ItemModel)
		}
		if back.Equippable == nil || back.Equippable.Slot != jitem.EquipSlotHead {
			t.Errorf("%d: equippable lost: %+v", v.Protocol, back.Equippable)
		}
		for _, c := range []struct {
			t    int32
			name string
		}{{jitem.CompItemModel, "minecraft:item_model"}, {jitem.CompEquippable, "minecraft:equippable"}, {jitem.CompItemName, "minecraft:item_name"}} {
			if got, want := p.Component(c.t), v.BuiltinID("minecraft:data_component_type", c.name); got != want {
				t.Errorf("%d: %s component id %d, want %d", v.Protocol, c.name, got, want)
			}
		}
	}
}
