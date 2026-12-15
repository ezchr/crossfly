package session

import (
	"time"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Hotbar slot resync. When the client uses an item, it names the item in its hotbar slot. If that is not
// what the server has there, the server sends the slot back. Clients sometimes keep their own item
// anyway (seen after a move between servers behind a proxy: a client held a head for minutes while the
// server had grass in that slot, and every InventorySlot sent back was ignored). The client also ignores
// a slot update that it takes for no change (PocketMine-MP notes this since 1.20.12). So a resend first
// clears the slot and then sends the item, and when the client keeps disagreeing the whole inventory is
// sent that way. A creative player whose client keeps reporting the slot empty has the server's stack
// dropped: the client will not show it, and creative items cost nothing.

const (
	// ghostFullResend: every this many mismatches in a row, the whole inventory is resent.
	ghostFullResend = 3
	// ghostDropMisses and ghostDropAfter: a creative player's slot is cleared once the client reported it
	// empty this many times in a row, over at least this long.
	ghostDropMisses = 5
	ghostDropAfter  = 3 * time.Second
)

// slotGhost is the hotbar slot the client last disagreed about.
type slotGhost struct {
	slot int
	// server is the stack the server had when the run of mismatches started.
	server item.Stack
	// misses counts the mismatches in a row, empty those where the client said the slot was empty.
	misses, empty int
	since         time.Time
}

// resyncSlot is called when the client says hotbar slot holds claimed while the server has actual.
func (s *Session) resyncSlot(slot int, actual, claimed item.Stack, c Controllable) {
	g := &s.ghost
	if g.misses == 0 || g.slot != slot || !g.server.Equal(actual) {
		*g = slotGhost{slot: slot, server: actual, since: time.Now()}
	}
	g.misses++
	if claimed.Empty() {
		g.empty++
	} else {
		g.empty = 0
	}

	if c != nil && !actual.Empty() && g.empty >= ghostDropMisses && time.Since(g.since) >= ghostDropAfter && c.GameMode().CreativeInventory() {
		s.conf.Log.Info("slot resync: client keeps showing this hotbar slot empty, dropping the server's stack (creative)", "slot", slot, "server-held", actual.String(), "misses", g.misses)
		*g = slotGhost{}
		_ = s.inv.SetItem(slot, item.Stack{})
		s.sendItem(item.Stack{}, slot, protocol.WindowIDInventory)
		return
	}
	if g.misses%ghostFullResend == 0 {
		s.conf.Log.Debug("slot resync: client keeps disagreeing, resending the whole inventory", "slot", slot, "misses", g.misses)
		s.resendInventory()
		return
	}
	s.resendSlot(slot, actual)
}

// slotAgrees is called when the client and the server agree on hotbar slot.
func (s *Session) slotAgrees(slot int) {
	if g := &s.ghost; g.misses > 0 && g.slot == slot {
		s.conf.Log.Debug("slot resync: client took the slot", "slot", slot, "misses", g.misses)
		*g = slotGhost{}
	}
}

// resendSlot sends a slot of the inventory as air, then as it is, so the client cannot take it for no change.
func (s *Session) resendSlot(slot int, it item.Stack) {
	s.sendItem(item.Stack{}, slot, protocol.WindowIDInventory)
	if !it.Empty() {
		s.sendItem(it, slot, protocol.WindowIDInventory)
	}
}

// resendInventory sends the whole inventory as air, then as it is, and the held item.
func (s *Session) resendInventory() {
	pk := &packet.InventoryContent{WindowID: protocol.WindowIDInventory, Content: make([]protocol.ItemInstance, s.inv.Size())}
	for i := range pk.Content {
		pk.Content[i] = instanceFromItem(s.br, item.Stack{})
	}
	s.writePacket(pk)
	s.sendInv(s.inv, protocol.WindowIDInventory)
}
