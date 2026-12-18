package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/creative"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

type creativeUser struct{ anvilUser }

func (*creativeUser) GameMode() world.GameMode { return world.GameModeCreative }

// Taking one item from the creative menu: the request creates a full stack in the created output slot
// and takes one. The rest must not stay there, or closing the inventory moves it into the inventory
// (the stack became 64).
func TestCreativeTakeOneLeavesNothing(t *testing.T) {
	anvilSessionTest(t, func(tx *world.Tx, s *Session, h *ItemStackRequestHandler) {
		id := -1
		for i, c := range creative.Items() {
			if c.Stack.MaxCount() == 64 {
				id = i + 1
				break
			}
		}
		if id < 0 {
			creative.RegisterItem(creative.Item{Stack: item.NewStack(block.Stone{}, 1)})
			id = len(creative.Items())
		}
		u := &creativeUser{}
		take := &protocol.TakeStackRequestAction{}
		take.Count, take.Source, take.Destination = 1, slotInfo(protocol.ContainerCreatedOutput, craftingResult, -7), slotInfo(protocol.ContainerInventory, 3, 0)
		if err := h.handleRequest(protocol.ItemStackRequest{RequestID: -7, Actions: []protocol.StackRequestAction{
			&protocol.CraftCreativeStackRequestAction{CreativeItemNetworkID: uint32(id), NumberOfCrafts: 1}, take,
		}}, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.inv.Item(3); got.Count() != 1 {
			t.Fatalf("inventory slot 3 holds %d, want 1", got.Count())
		}
		if left, _ := s.ui.Item(craftingResult); !left.Empty() {
			t.Fatalf("created output still holds %v after the request", left)
		}
	})
}
