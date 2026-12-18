package session

import (
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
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

// offUseRecorder records whether each block use came through the off hand.
type offUseRecorder struct {
	*handsUser
	offUses int
}

func (u *offUseRecorder) UseItemOnBlock(pos cube.Pos, face cube.Face, clickPos mgl64.Vec3) {
	if u.offUse {
		u.offUses++
	}
	u.handsUser.UseItemOnBlock(pos, face, clickPos)
}

// A Bedrock client with Off-hand Parity places the off hand block, while the main hand holds an item
// with no use on the block, in a transaction with Hand at the main hand and the off hand item as the
// held item. The block is placed from the off hand and the hotbar slot is not sent back.
func TestOffhandPlaceClaimedAsMainHand(t *testing.T) {
	ingots := item.NewStack(item.NetheriteIngot{}, 64)
	heldUseTest(t, ingots, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &offUseRecorder{handsUser: &handsUser{useUser: uu}}
		carpet := item.NewStack(block.Carpet{Colour: item.ColourWhite()}, 1)
		_ = s.offHand.SetItem(0, carpet)
		ingotsID := stackFromItemWithID(s, 0)
		written(s)
		pk := &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType:       protocol.UseItemActionClickBlock,
			Hand:             protocol.HandSlotMainHand,
			BlockPosition:    protocol.BlockPos{0, 10, 0},
			BlockFace:        int32(cube.FaceUp),
			HotBarSlot:       0,
			HeldItem:         protocol.ItemInstance{Stack: stackFromItem(s.br, carpet)},
			ClickedPosition:  [3]float32{0.5, 1, 0.5},
			ClientPrediction: protocol.ClientPredictionSuccess,
		}}
		if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if u.usedOnBlock != 1 || u.offUses != 1 {
			t.Fatalf("used %d times, %d through the off hand; want one off hand use", u.usedOnBlock, u.offUses)
		}
		for _, pk := range written(s) {
			switch pk := pk.(type) {
			case *packet.InventorySlot:
				if pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 && pk.NewItem.StackNetworkID != ingotsID {
					t.Fatalf("hotbar slot 0 sent back as a new stack for an off hand placement")
				}
			case *packet.MobEquipment, *packet.PlayerHotBar:
				t.Fatalf("held slot sent for an off hand placement: %#v", pk)
			}
		}

		// Without Off-hand Parity the claim is a main hand mismatch: nothing is used.
		s.offhandParity = false
		u.usedOnBlock, u.offUses = 0, 0
		if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if u.usedOnBlock != 0 {
			t.Fatalf("used %d times without Off-hand Parity, want 0", u.usedOnBlock)
		}
	})
}

// With the last hotbar slot selected (empty), a block in the first and grass in the off hand, use and
// break transactions that name slot 0 and the off hand grass must not move the selection to slot 0.
func TestUseKeepsSelectedSlot(t *testing.T) {
	ingots := item.NewStack(item.NetheriteIngot{}, 64)
	heldUseTest(t, ingots, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &breakUser{handsUser: &handsUser{useUser: uu}}
		*s.heldSlot = 8
		grass := item.NewStack(block.Grass{}, 1)
		_ = s.offHand.SetItem(0, grass)
		written(s)
		for _, action := range []uint32{protocol.UseItemActionClickBlock, protocol.UseItemActionClickAir, protocol.UseItemActionBreakBlock} {
			pk := &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
				ActionType:      action,
				Hand:            protocol.HandSlotMainHand,
				BlockPosition:   protocol.BlockPos{0, 10, 0},
				BlockFace:       int32(cube.FaceUp),
				HotBarSlot:      0,
				HeldItem:        protocol.ItemInstance{Stack: stackFromItem(s.br, grass)},
				ClickedPosition: [3]float32{0.5, 1, 0.5},
			}}
			if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
				t.Fatal(err)
			}
			if *s.heldSlot != 8 {
				t.Fatalf("action %d: selected slot moved to %d, want 8", action, *s.heldSlot)
			}
		}
		for _, pk := range written(s) {
			switch pk := pk.(type) {
			case *packet.MobEquipment:
				if pk.HotBarSlot != 8 {
					t.Fatalf("client told to select slot %d", pk.HotBarSlot)
				}
			case *packet.PlayerHotBar:
				if pk.SelectedHotBarSlot != 8 {
					t.Fatalf("client told to select slot %d", pk.SelectedHotBarSlot)
				}
			}
		}
	})
}

// breakUser is a handsUser that can break blocks.
type breakUser struct{ *handsUser }

func (*breakUser) BreakBlock(cube.Pos) {}

// stackFromItemWithID returns the stack network ID the session gave hotbar slot.
func stackFromItemWithID(s *Session, slot int) int32 {
	it, _ := s.inv.Item(slot)
	return instanceFromItem(s.br, it).StackNetworkID
}

// A 1.26.70 client breaks a block with Hand at the off hand, slot 0 (the off hand's own slot) and the off
// hand item, while hotbar slot 8 is selected: the block is broken and the selection stays on slot 8.
func TestOffhandBreakKeepsSelectedSlot(t *testing.T) {
	skull := item.NewStack(block.Stone{}, 1)
	heldUseTest(t, skull, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &countBreaks{breakUser: &breakUser{handsUser: &handsUser{useUser: uu}}}
		*s.heldSlot = 8
		grass := item.NewStack(block.Grass{}, 1)
		_ = s.offHand.SetItem(0, grass)
		written(s)
		pk := &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
			ActionType:    protocol.UseItemActionBreakBlock,
			Hand:          protocol.HandSlotOffHand,
			BlockPosition: protocol.BlockPos{0, 10, 0},
			HotBarSlot:    0,
			HeldItem:      protocol.ItemInstance{Stack: stackFromItem(s.br, grass)},
		}}
		if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if *s.heldSlot != 8 || u.breaks != 1 {
			t.Fatalf("selected %d, breaks %d; want slot 8 kept and one break", *s.heldSlot, u.breaks)
		}
		for _, pk := range written(s) {
			if pk, ok := pk.(*packet.InventorySlot); ok && pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 {
				t.Fatalf("hotbar slot 0 resent for an off hand break")
			}
		}
	})
}

type countBreaks struct {
	*breakUser
	breaks int
}

func (u *countBreaks) BreakBlock(cube.Pos) { u.breaks++ }

// The 1.26.70 client places its off hand block with an empty selected slot 8 in two transactions: a main
// hand one (slot 8, air) and an off hand one (hand 1, slot 0, the block). The block is placed once, from
// the off hand, and the selection stays on slot 8.
func TestOffhandPlaceFromEmptySlot8(t *testing.T) {
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, uu *useUser) {
		s.offhandParity = true
		u := &offUseRecorder{handsUser: &handsUser{useUser: uu}}
		*s.heldSlot = 8
		_ = s.inv.SetItem(0, item.NewStack(block.Grass{}, 1))
		concrete := item.NewStack(block.Concrete{Colour: item.ColourRed()}, 1)
		_ = s.offHand.SetItem(0, concrete)
		for _, d := range []*protocol.UseItemTransactionData{
			{ActionType: protocol.UseItemActionClickBlock, TriggerType: 1, Hand: protocol.HandSlotMainHand, HotBarSlot: 8},
			{ActionType: protocol.UseItemActionClickBlock, TriggerType: 1, Hand: protocol.HandSlotOffHand, HotBarSlot: 0, HeldItem: protocol.ItemInstance{Stack: stackFromItem(s.br, concrete)}},
		} {
			d.BlockPosition, d.BlockFace, d.ClickedPosition = protocol.BlockPos{0, 10, 0}, int32(cube.FaceUp), [3]float32{0.5, 1, 0.5}
			if err := (&InventoryTransactionHandler{}).Handle(&packet.InventoryTransaction{TransactionData: d}, s, tx, u); err != nil {
				t.Fatal(err)
			}
		}
		if u.offUses != 1 || *s.heldSlot != 8 {
			t.Fatalf("off hand uses %d, selected %d; want one off hand placement and slot 8", u.offUses, *s.heldSlot)
		}
	})
}
