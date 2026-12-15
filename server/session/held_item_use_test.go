package session

import (
	"context"
	"log/slog"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// useUser is a Controllable that holds the item in its session's inventory at the held slot and
// counts the item uses the session asks of it.
type useUser struct {
	Controllable
	s            *Session
	usedOnBlock  int
	usedInTheAir int
}

func (u *useUser) HeldItems() (item.Stack, item.Stack) {
	it, _ := u.s.inv.Item(int(*u.s.heldSlot))
	return it, item.Stack{}
}
func (u *useUser) SetHeldSlot(slot int) error { *u.s.heldSlot = uint32(slot); return nil }
func (u *useUser) UseItemOnBlock(cube.Pos, cube.Face, mgl64.Vec3) {
	u.usedOnBlock++
}
func (u *useUser) UseItem()             { u.usedInTheAir++ }
func (u *useUser) Position() mgl64.Vec3 { return mgl64.Vec3{0.5, 11, 0.5} }

// heldUseTest runs f with a session whose hotbar slot 0 holds server, the item the server has there.
func heldUseTest(t *testing.T, server item.Stack, f func(tx *world.Tx, s *Session, u *useUser)) {
	t.Helper()
	w := world.Config{Log: slog.New(slog.DiscardHandler), Synchronous: true}.New()
	defer func() { _ = w.Close() }()
	s := newTestSession()
	s.packets = make(chan packet.Packet, 1024)
	s.inv = inventory.New(36, nil)
	s.ui = inventory.New(51, nil)
	s.offHand = inventory.New(1, nil)
	s.armour = inventory.NewArmour(nil)
	s.heldSlot = new(uint32)
	_ = s.inv.SetItem(0, server)
	u := &useUser{s: s}
	if err := w.Do(func(tx *world.Tx) {
		tx.SetBlock(cube.Pos{0, 10, 0}, block.Stone{}, nil)
		s.inv.SlotFunc(s.broadcastInvFunc(tx, u))
		f(tx, s, u)
	}).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// use sends the client's UseItem transaction for slot 0, the client saying it holds claimed.
func use(t *testing.T, tx *world.Tx, s *Session, u *useUser, action uint32, claimed protocol.ItemStack) {
	t.Helper()
	pk := &packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType:       action,
		BlockPosition:    protocol.BlockPos{0, 10, 0},
		BlockFace:        int32(cube.FaceUp),
		HotBarSlot:       0,
		HeldItem:         protocol.ItemInstance{Stack: claimed},
		ClickedPosition:  [3]float32{0.5, 1, 0.5},
		ClientPrediction: protocol.ClientPredictionSuccess,
	}}
	if err := (&InventoryTransactionHandler{}).Handle(pk, s, tx, u); err != nil {
		t.Fatal(err)
	}
}

// A client that shows an empty hand where the server still has a block (an out-of-date slot) places
// nothing: the server does not use its own block for it. The slot is sent to it again under a new stack
// network ID, and the blocks it clicked are sent again.
func TestUseItemOnBlockClientEmptyHand(t *testing.T) {
	iron := item.NewStack(block.Iron{}, 1)
	heldUseTest(t, iron, func(tx *world.Tx, s *Session, u *useUser) {
		before, _ := s.inv.Item(0)
		written(s)
		use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{})
		if u.usedOnBlock != 0 {
			t.Fatalf("an empty hand used the server's iron block on the block %d times", u.usedOnBlock)
		}
		var resent *protocol.ItemInstance
		blocks := map[protocol.BlockPos]bool{}
		for _, pk := range written(s) {
			switch pk := pk.(type) {
			case *packet.InventorySlot:
				if pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 {
					resent = &pk.NewItem
				}
			case *packet.UpdateBlock:
				blocks[pk.Position] = true
			}
		}
		if resent == nil {
			t.Fatal("slot 0 was not sent again")
		}
		if got := stackToItem(s.br, resent.Stack); !got.Equal(iron) {
			t.Fatalf("slot 0 sent as %v, want %v", got, iron)
		}
		if resent.StackNetworkID == item_id(before) || resent.StackNetworkID == 0 {
			t.Fatalf("slot 0 sent again with stack network ID %d (before %d), want a new one", resent.StackNetworkID, item_id(before))
		}
		if after, _ := s.inv.Item(0); item_id(after) != resent.StackNetworkID || !after.Equal(iron) {
			t.Fatalf("server slot 0 is %v (id %d), sent id %d", after, item_id(after), resent.StackNetworkID)
		}
		if !blocks[protocol.BlockPos{0, 10, 0}] || !blocks[protocol.BlockPos{0, 11, 0}] {
			t.Fatalf("clicked blocks sent again: %v, want 0 10 0 and 0 11 0", blocks)
		}

		// The client, now holding the block, places it.
		use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, iron))
		if u.usedOnBlock != 1 {
			t.Fatalf("matching held item used %d times, want 1", u.usedOnBlock)
		}
	})
}

// Only the kind of item has to match: a count or durability the client has wrong does not stop the use,
// a different item does, and so does an item in a hand the server has empty.
func TestUseItemHeldKind(t *testing.T) {
	heldUseTest(t, item.NewStack(block.Planks{Wood: block.BambooWood()}, 3), func(tx *world.Tx, s *Session, u *useUser) {
		use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, item.NewStack(block.Planks{Wood: block.BambooWood()}, 9)))
		if u.usedOnBlock != 1 {
			t.Fatalf("same planks with another count used %d times, want 1", u.usedOnBlock)
		}
		use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, item.NewStack(block.Planks{Wood: block.OakWood()}, 3)))
		if u.usedOnBlock != 1 {
			t.Fatal("oak planks claimed: the server's bamboo planks were used")
		}
		// An item the server cannot read is no claim: the server's item is used as before.
		use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 32000}, Count: 1})
		if u.usedOnBlock != 2 {
			t.Fatalf("unreadable claim: used %d times, want 2", u.usedOnBlock)
		}
	})
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, u *useUser) {
		use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, item.NewStack(block.Iron{}, 1)))
		if u.usedOnBlock != 0 {
			t.Fatal("an iron block the server does not have was used")
		}
		use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{})
		if u.usedOnBlock != 1 {
			t.Fatal("an empty hand on both sides did not click the block")
		}
	})
}

// Using an item in the air checks the held item the same way.
func TestUseItemInAirClientEmptyHand(t *testing.T) {
	pearl := item.NewStack(item.EnderPearl{}, 16)
	heldUseTest(t, pearl, func(tx *world.Tx, s *Session, u *useUser) {
		use(t, tx, s, u, protocol.UseItemActionClickAir, protocol.ItemStack{})
		if u.usedInTheAir != 0 {
			t.Fatal("an empty hand threw the server's ender pearl")
		}
		use(t, tx, s, u, protocol.UseItemActionClickAir, stackFromItem(s.br, pearl))
		if u.usedInTheAir != 1 {
			t.Fatalf("matching ender pearl used %d times, want 1", u.usedInTheAir)
		}
	})
}
