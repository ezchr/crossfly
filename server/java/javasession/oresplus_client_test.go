package javasession

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// clientReader reads an item stack the way a Java client of one version does (ItemStack
// OPTIONAL_STREAM_CODEC and the DataComponent stream codecs, ported from Mojang's decompiled 26.4,
// 26.3 and 26.2 code) for the components Crossfly puts on custom items. Any other component, a
// short read or a byte left over is an error: the client would fail to decode the packet.
type clientReader struct {
	v     *version.Version
	r     *wire.Reader
	names map[int32]string // the version's data component type ids
}

var clientComponents = []string{"max_stack_size", "max_damage", "damage", "unbreakable", "custom_name",
	"item_name", "item_model", "lore", "enchantments", "equippable", "dyed_color", "repair_cost"}

func newClientReader(v *version.Version, b []byte) *clientReader {
	c := &clientReader{v: v, r: wire.NewReader(b), names: map[int32]string{}}
	for _, n := range clientComponents {
		if id := v.BuiltinID("minecraft:data_component_type", "minecraft:"+n); id >= 0 {
			c.names[id] = n
		}
	}
	return c
}

// nbt skips a network NBT tag of type t (no name).
func (c *clientReader) nbt(t byte, depth int) error {
	r := c.r
	if depth > 64 {
		return fmt.Errorf("nbt too deep")
	}
	skip := func(n int) { r.Off += n }
	switch t {
	case 1:
		skip(1)
	case 2:
		skip(2)
	case 3, 5:
		skip(4)
	case 4, 6:
		skip(8)
	case 7:
		skip(int(r.Int32()))
	case 8:
		n := int(r.Byte())<<8 | int(r.Byte())
		skip(n)
	case 9:
		et, n := r.Byte(), int(r.Int32())
		for range n {
			if err := c.nbt(et, depth+1); err != nil {
				return err
			}
		}
	case 10:
		for {
			et := r.Byte()
			if r.Err != nil || et == 0 {
				break
			}
			n := int(r.Byte())<<8 | int(r.Byte())
			skip(n)
			if err := c.nbt(et, depth+1); err != nil {
				return err
			}
		}
	case 11:
		skip(4 * int(r.Int32()))
	case 12:
		skip(8 * int(r.Int32()))
	default:
		return fmt.Errorf("nbt tag type %d", t)
	}
	if r.Off > len(r.B) {
		return fmt.Errorf("nbt past the end")
	}
	return nil
}

// sound reads a Holder<SoundEvent>: a registry id + 1, or 0 and an inline event.
func (c *clientReader) sound() {
	if c.r.VarInt() == 0 {
		c.r.String(32767)
		if c.r.Bool() {
			c.r.Float32()
		}
	}
}

func (c *clientReader) component(name string) error {
	r := c.r
	switch name {
	case "max_stack_size", "max_damage", "damage", "repair_cost":
		r.VarInt()
	case "unbreakable":
	case "custom_name", "item_name":
		return c.nbt(r.Byte(), 0)
	case "item_model":
		r.String(32767)
	case "lore":
		n := r.VarInt()
		if n > 256 {
			return fmt.Errorf("lore %d lines", n)
		}
		for range n {
			if err := c.nbt(r.Byte(), 0); err != nil {
				return err
			}
		}
	case "enchantments":
		for range r.VarInt() {
			r.VarInt()
			r.VarInt()
		}
	case "dyed_color":
		r.Int32()
	case "equippable":
		// Equippable.STREAM_CODEC: slot, equip sound (optional from 26.4), asset, camera
		// overlay, allowed entities, five flags, shearing sound (optional from 26.4).
		opt := c.v.Protocol >= 778
		if slot := r.VarInt(); slot < 0 || slot > 7 {
			return fmt.Errorf("equipment slot %d", slot)
		}
		if !opt || r.Bool() {
			c.sound()
		}
		if r.Bool() {
			r.String(32767)
		}
		if r.Bool() {
			r.String(32767)
		}
		if r.Bool() {
			if n := r.VarInt(); n == 0 {
				r.String(32767)
			} else {
				for range n - 1 {
					r.VarInt()
				}
			}
		}
		for range 5 {
			if b := r.Byte(); b > 1 {
				return fmt.Errorf("bool %d", b)
			}
		}
		if !opt || r.Bool() {
			c.sound()
		}
	default:
		return fmt.Errorf("no codec for %s", name)
	}
	return nil
}

// stack reads one optional item stack.
func (c *clientReader) stack() error {
	r := c.r
	if count := r.VarInt(); count <= 0 {
		return r.Err
	}
	if id := r.VarInt(); id < 0 {
		return fmt.Errorf("item id %d", id)
	}
	added, removed := r.VarInt(), r.VarInt()
	for range added {
		t := r.VarInt()
		name, ok := c.names[t]
		if !ok {
			return fmt.Errorf("component type %d not expected", t)
		}
		if err := c.component(name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if r.Err != nil || r.Off > len(r.B) {
			return fmt.Errorf("%s: short read", name)
		}
	}
	for range removed {
		r.VarInt()
	}
	return r.Err
}

// done reports leftover bytes.
func (c *clientReader) done() error {
	if c.r.Err != nil {
		return c.r.Err
	}
	if c.r.Off != len(c.r.B) {
		return fmt.Errorf("%d of %d bytes read", c.r.Off, len(c.r.B))
	}
	return nil
}

type oresPlusJavaItem struct {
	ID             string `json:"id"`
	JavaBase       string `json:"java_base"`
	Name           string `json:"name"`
	ArmorSlot      string `json:"armor_slot"`
	EquipmentAsset string `json:"equipment_asset"`
	HeadModel      bool   `json:"head_model"`
}

// Every Ores Plus item, registered for Java as dfmain-cf's oresplus.RegisterJava does from the
// Paper manifest, is read back by each client version's own codecs, alone and with the components
// a worn or held item gets on top (damage, name, lore, enchantments). Stacks reach clients through
// EncodeFor in every packet that has one (set_equipment, container content, set slot, entity data),
// so this covers them all. 26.4 kicked players for the equippable component (its sounds became
// optional).
func TestOresPlusItemsDecodeLikeClients(t *testing.T) {
	b, err := os.ReadFile("testdata/oresplus_java_items.json")
	if err != nil {
		t.Fatal(err)
	}
	var items []oresPlusJavaItem
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	slots := map[string]int32{"head": jitem.EquipSlotHead, "chest": jitem.EquipSlotChest, "legs": jitem.EquipSlotLegs, "feet": jitem.EquipSlotFeet}
	worn := 0
	for _, it := range items {
		ci := CustomItem{Base: it.JavaBase, Model: it.ID, Name: it.Name}
		if slot, ok := slots[it.ArmorSlot]; ok {
			ci.Wear, ci.Slot = true, slot
			if !it.HeadModel {
				ci.Asset = it.EquipmentAsset
			}
			worn++
		}
		if err := RegisterCustomItem(it.ID, ci); err != nil {
			t.Fatal(err)
		}
		for extra := range 2 {
			var js jitem.Stack
			js.Reset()
			js.Count = 1
			if !applyCustomItem(it.ID, &js) {
				t.Fatalf("%s not applied", it.ID)
			}
			if extra == 1 {
				js.MaxDamage, js.Damage = 500, 7
				js.Add(jitem.CompMaxDamage)
				js.Add(jitem.CompDamage)
				js.CustomName = itemText("§bNamed " + it.Name)
				js.Add(jitem.CompCustomName)
				js.Lore = []jitem.Text{itemText("line one"), itemText("line two")}
				js.Add(jitem.CompLore)
				js.Enchantments = []jitem.Enchantment{{ID: 0, Level: 3}}
				js.Add(jitem.CompEnchantments)
				js.Add(jitem.CompUnbreakable)
			}
			for _, v := range version.All {
				var w wire.Writer
				js.EncodeFor(&w, jitem.For(v))
				// Two stacks back to back, as in container content and set_equipment.
				w.Raw(append([]byte(nil), w.B...))
				c := newClientReader(v, w.B)
				for range 2 {
					if err := c.stack(); err != nil {
						t.Fatalf("%d: %s (extra %d): %v\n% x", v.Protocol, it.ID, extra, err, w.B)
					}
				}
				if err := c.done(); err != nil {
					t.Fatalf("%d: %s (extra %d): %v\n% x", v.Protocol, it.ID, extra, err, w.B)
				}
			}
		}
	}
	if len(items) < 200 || worn < 80 {
		t.Fatalf("%d items, %d wearable: manifest incomplete", len(items), worn)
	}
}
