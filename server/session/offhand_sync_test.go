package session

import (
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// handsUser is a useUser with an off hand: HeldItems, SetHeldItems and UseOffHand as the player has them.
type handsUser struct {
	*useUser
	offUse bool
}

func (u *handsUser) HeldItems() (item.Stack, item.Stack) {
	main, _ := u.s.inv.Item(int(*u.s.heldSlot))
	off, _ := u.s.offHand.Item(0)
	if u.offUse {
		return off, main
	}
	return main, off
}

func (u *handsUser) SetHeldItems(main, off item.Stack) {
	if u.offUse {
		main, off = off, main
	}
	_ = u.s.inv.SetItem(int(*u.s.heldSlot), main)
	_ = u.s.offHand.SetItem(0, off)
}

func (u *handsUser) UseOffHand(f func()) {
	u.offUse = true
	defer func() { u.offUse = false }()
	f()
}

// One F press reaches the server as the swap input flag and as a swap player action, a tick (50 ms)
// apart. The hands must be swapped once, not swapped and swapped back.
func TestSwapOffhandOncePerPress(t *testing.T) {
	stone := item.NewStack(block.Stone{}, 5)
	heldUseTest(t, stone, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &handsUser{useUser: uu}
		s.swapOffhand(u)
		s.lastOffhandSwap = s.lastOffhandSwap.Add(-50 * time.Millisecond)
		s.swapOffhand(u)
		main, off := u.HeldItems()
		if !main.Empty() || !off.Equal(stone) {
			t.Fatalf("after one press: main %v, off %v; want the stone in the off hand", main, off)
		}
		// A second press, later, swaps back.
		s.lastOffhandSwap = s.lastOffhandSwap.Add(-time.Second)
		s.swapOffhand(u)
		if main, _ := u.HeldItems(); !main.Equal(stone) {
			t.Fatalf("after a second press: main %v, want the stone back", main)
		}
	})
}

// Placing a block from the off hand while the client has selected another hotbar slot than the server
// last knew: the block is used, and no whole inventory is sent (that bounced every hotbar slot and
// undid the client's placement).
func TestOffhandPlaceUsesTheBlock(t *testing.T) {
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &handsUser{useUser: uu}
		stone := item.NewStack(block.Stone{}, 5)
		_ = s.offHand.SetItem(0, stone)
		written(s)
		for i := 0; i < 20; i++ {
			pk := &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
				ActionType:       protocol.UseItemActionClickBlock,
				Hand:             protocol.HandSlotOffHand,
				BlockPosition:    protocol.BlockPos{0, 10, 0},
				BlockFace:        int32(cube.FaceUp),
				HotBarSlot:       8,
				HeldItem:         protocol.ItemInstance{Stack: stackFromItem(s.br, stone)},
				ClickedPosition:  [3]float32{0.5, 1, 0.5},
				ClientPrediction: protocol.ClientPredictionSuccess,
			}}
			if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
				t.Fatal(err)
			}
		}
		if u.usedOnBlock != 20 {
			t.Fatalf("off hand stone used %d times, want 20", u.usedOnBlock)
		}
		for _, pk := range written(s) {
			if pk, ok := pk.(*packet.InventoryContent); ok {
				t.Fatalf("whole window %d sent for an off hand placement", pk.WindowID)
			}
		}
	})
}
