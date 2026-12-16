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
	mode         world.GameMode
}

func (u *useUser) GameMode() world.GameMode {
	if u.mode == nil {
		return world.GameModeSurvival
	}
	return u.mode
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
// nothing: the server does not use its own block for it. The slot is sent to it again as the block, under
// a new stack network ID, never as air, and the blocks it clicked are sent again.
func TestUseItemOnBlockClientEmptyHand(t *testing.T) {
	iron := item.NewStack(block.Iron{}, 1)
	heldUseTest(t, iron, func(tx *world.Tx, s *Session, u *useUser) {
		before, _ := s.inv.Item(0)
		written(s)
		use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{})
		if u.usedOnBlock != 0 {
			t.Fatalf("an empty hand used the server's iron block on the block %d times", u.usedOnBlock)
		}
		var slot0 []protocol.ItemInstance
		blocks := map[protocol.BlockPos]bool{}
		for _, pk := range written(s) {
			switch pk := pk.(type) {
			case *packet.InventorySlot:
				if pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 {
					slot0 = append(slot0, pk.NewItem)
				}
			case *packet.InventoryContent:
				t.Fatalf("whole window %d sent for one disputed slot", pk.WindowID)
			case *packet.UpdateBlock:
				blocks[pk.Position] = true
			}
		}
		if len(slot0) == 0 {
			t.Fatal("slot 0 not sent again")
		}
		for _, it := range slot0 {
			if got := stackToItem(s.br, it.Stack); !got.Equal(iron) || it.StackNetworkID == item_id(before) {
				t.Fatalf("slot 0 sent as %v (id %d), want %v under a new id (old %d)", got, it.StackNetworkID, iron, item_id(before))
			}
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

// Rapid right clicks (a player report): many uses in a row, the client reporting either a count
// that lags behind the server or an empty hand. The server's stack is never cleared or dropped (creative
// included), no whole inventory is sent (every slot would bounce), a lagging count is no disagreement,
// and a real disagreement resends the one slot at most once a second.
func TestRapidClicksStaySynced(t *testing.T) {
	logs := item.NewStack(block.Log{Wood: block.WarpedWood()}, 64)
	for _, mode := range []world.GameMode{world.GameModeSurvival, world.GameModeCreative} {
		heldUseTest(t, logs, func(tx *world.Tx, s *Session, u *useUser) {
			u.mode = mode
			written(s)
			// Lagging counts: all uses go through and nothing is resent but the hands.
			for i := 0; i < 50; i++ {
				use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, logs.Grow(-(i%3))))
			}
			if u.usedOnBlock != 50 {
				t.Fatalf("%v: lagging counts: used %d times, want 50", mode, u.usedOnBlock)
			}
			newIDs := 0
			before, _ := s.inv.Item(0)
			for _, pk := range written(s) {
				switch pk := pk.(type) {
				case *packet.InventoryContent:
					t.Fatalf("%v: lagging counts: whole window %d sent", mode, pk.WindowID)
				case *packet.InventorySlot:
					if pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 && pk.NewItem.StackNetworkID != item_id(before) {
						newIDs++
					}
				}
			}
			if newIDs != 0 {
				t.Fatalf("%v: lagging counts: slot 0 sent under a new id %d times", mode, newIDs)
			}

			// An empty hand claimed many times: one resend, nothing used, the stack kept.
			for i := 0; i < 50; i++ {
				use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{})
			}
			ids := map[int32]bool{}
			for _, pk := range written(s) {
				switch pk := pk.(type) {
				case *packet.InventoryContent:
					t.Fatalf("%v: empty claims: whole window %d sent", mode, pk.WindowID)
				case *packet.InventorySlot:
					if pk.WindowID == protocol.WindowIDInventory && pk.Slot == 0 {
						if stackToItem(s.br, pk.NewItem.Stack).Empty() {
							t.Fatalf("%v: slot 0 sent as air", mode)
						}
						ids[pk.NewItem.StackNetworkID] = true
					}
				}
			}
			if len(ids) != 1 || ids[item_id(before)] {
				t.Fatalf("%v: empty claims: slot 0 sent under ids %v, want one new id (old %d)", mode, ids, item_id(before))
			}
			if u.usedOnBlock != 50 {
				t.Fatalf("%v: an empty hand used the server's logs", mode)
			}
			after, _ := s.inv.Item(0)
			if !after.Equal(logs) {
				t.Fatalf("%v: slot 0 holds %v, want the logs kept", mode, after)
			}
			// The client takes the slot and uses it.
			use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, after))
			if u.usedOnBlock != 51 {
				t.Fatalf("%v: client agreeing again: used %d times, want 51", mode, u.usedOnBlock)
			}
		})
	}
}
