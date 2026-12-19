package javasession

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	jitem "github.com/ezchr/go-mcjava/item"
)

func elytraTotal(st *itemState) int {
	n := itemsTotal(st.inv, item.Elytra{}) + itemsTotal(st.armour.Inventory(), item.Elytra{}) + itemsTotal(st.ui, item.Elytra{}) + itemsTotal(st.offHand, item.Elytra{})
	return n
}

// Taking an elytra off (chest slot 6 to the inventory) must leave exactly one elytra.
func TestElytraTakeOffOnce(t *testing.T) {
	el := item.NewStack(item.Elytra{}, 1)
	for _, gm := range []world.GameMode{world.GameModeSurvival, world.GameModeCreative} {
		w := itemsTestWorld(t)
		// Survival clicks: pick up + put down, shift-click, hotbar swap.
		for name, seq := range map[string][][3]int{
			"pickup":    {{6, 0, clickPickup}, {20, 0, clickPickup}},
			"quickmove": {{6, 0, clickQuickMove}},
			"swap":      {{6, 0, clickSwap}},
		} {
			s, st, c := itemsTestPlayer(gm)
			_ = st.armour.Inventory().SetItem(1, el)
			itemsDo(t, w, func(tx *world.Tx) {
				for _, k := range seq {
					itemsClick(s, tx, c, k[0], k[1], k[2])
				}
				c.MoveItemsToInventory()
			})
			if n := elytraTotal(st); n != 1 {
				t.Errorf("%v %s: %d elytras", gm, name, n)
			}
		}
		if gm != world.GameModeCreative {
			continue
		}
		// Creative screen: shift-click (target first, then source cleared) and pick up/put down.
		var js jitem.Stack
		javaStack(el, &js)
		for name, seq := range map[string][]int{"shift": {20, 6}, "drag": {6, 20}} {
			s, st, c := itemsTestPlayer(gm)
			_ = st.armour.Inventory().SetItem(1, el)
			for _, slot := range seq {
				if slot == 6 {
					s.creativeSlot(c, 6, &jitem.Stack{})
				} else {
					cp := js
					s.creativeSlot(c, slot, &cp)
				}
			}
			if n := elytraTotal(st); n != 1 {
				t.Errorf("creative %s: %d elytras", name, n)
			}
		}
	}
}
