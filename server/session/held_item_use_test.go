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
// nothing: the server does not use its own block for it. The slot is sent to it again, first as air so
// the client cannot take it for no change, and the blocks it clicked are sent again.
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
			case *packet.UpdateBlock:
				blocks[pk.Position] = true
			}
		}
		if len(slot0) != 2 {
			t.Fatalf("slot 0 sent %d times, want 2 (air, then the block)", len(slot0))
		}
		if !stackToItem(s.br, slot0[0].Stack).Empty() || slot0[0].StackNetworkID != 0 {
			t.Fatalf("slot 0 first sent as %v, want air", stackToItem(s.br, slot0[0].Stack))
		}
		if got := stackToItem(s.br, slot0[1].Stack); !got.Equal(iron) || slot0[1].StackNetworkID != item_id(before) {
			t.Fatalf("slot 0 then sent as %v (id %d), want %v (id %d)", got, slot0[1].StackNetworkID, iron, item_id(before))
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

// A client that keeps disagreeing gets its whole inventory again every third time, cleared first. A
// creative player whose client keeps showing the slot empty loses the server's stack there; a survival
// player keeps it.
func TestSlotResyncKeepsDisagreeing(t *testing.T) {
	grass := item.NewStack(block.Grass{}, 1)
	for _, mode := range []world.GameMode{world.GameModeSurvival, world.GameModeCreative} {
		heldUseTest(t, grass, func(tx *world.Tx, s *Session, u *useUser) {
			u.mode = mode
			written(s)
			for i := 1; i <= ghostDropMisses; i++ {
				if i == ghostDropMisses {
					s.ghost.since = s.ghost.since.Add(-ghostDropAfter)
				}
				use(t, tx, s, u, protocol.UseItemActionClickBlock, protocol.ItemStack{})
				var contents []*packet.InventoryContent
				cleared := 0
				for _, pk := range written(s) {
					if pk, ok := pk.(*packet.InventoryContent); ok && pk.WindowID == protocol.WindowIDInventory {
						contents = append(contents, pk)
						if stackToItem(s.br, pk.Content[0].Stack).Empty() {
							cleared++
						}
					}
				}
				want := 0
				if i%ghostFullResend == 0 {
					want = 1
				}
				if i == ghostDropMisses && mode == world.GameModeCreative {
					continue // dropped: slot 0 is air from here on
				}
				if cleared != want {
					t.Fatalf("mismatch %d: inventory sent cleared %d times, want %d", i, cleared, want)
				}
				if len(contents) == 0 || !stackToItem(s.br, contents[len(contents)-1].Content[0].Stack).Equal(grass) {
					t.Fatalf("mismatch %d: inventory not sent as it is after the clear", i)
				}
			}
			after, _ := s.inv.Item(0)
			// The empty hand clicks the block once the ghost stack is gone; the grass is never used.
			if wantUses := map[bool]int{true: 1, false: 0}[after.Empty()]; u.usedOnBlock != wantUses {
				t.Fatalf("block clicked %d times with slot 0 holding %v, want %d", u.usedOnBlock, after, wantUses)
			}
			if mode == world.GameModeCreative && !after.Empty() {
				t.Fatalf("creative: slot 0 still holds %v after %d empty claims", after, ghostDropMisses)
			}
			if mode == world.GameModeSurvival && !after.Equal(grass) {
				t.Fatalf("survival: slot 0 holds %v, want the grass kept", after)
			}
			// Once the client agrees, the run of mismatches is over.
			use(t, tx, s, u, protocol.UseItemActionClickBlock, stackFromItem(s.br, after))
			if s.ghost.misses != 0 {
				t.Fatalf("client agreed, ghost still counts %d misses", s.ghost.misses)
			}
		})
	}
}
