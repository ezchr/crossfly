package session

import (
	"time"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Hotbar slot resync. When the client uses an item, it names the item in its hotbar slot. A different
// count or durability is normal while uses are in flight (rapid clicks: the client reports the stack from
// before the server applied the previous use) and is not a disagreement. A different kind of item is: the
// server then sends that one slot again under a new stack network ID, so the client cannot take it for no
// change, and refreshes the held item. This happens at most once per resyncInterval for a slot, so rapid
// clicks do not flood the client with updates (every new stack makes the hotbar slot bounce). The slot is
// never sent as air first, the whole inventory is never resent, and the server never clears or drops a
// stack here: the server's inventory is the truth.

// resyncInterval is the shortest time between two resends of the same hotbar slot.
const resyncInterval = time.Second

// slotResync remembers the last resend of a hotbar slot.
type slotResync struct {
	slot int
	at   time.Time
}

// resyncSlot is called when the client says hotbar slot holds claimed while the server has actual.
func (s *Session) resyncSlot(slot int, actual, claimed item.Stack, c Controllable) {
	if sameItemKind(claimed, actual) {
		return
	}
	g := &s.resync
	if g.slot == slot && !g.at.IsZero() && time.Since(g.at) < resyncInterval {
		return
	}
	*g = slotResync{slot: slot, at: time.Now()}
	s.conf.Log.Debug("slot resync: resending the hotbar slot", "slot", slot, "client-held", claimed.String(), "server-held", actual.String())
	if !actual.Empty() {
		// Grow(0) gives the stack a new stack network ID; setting it sends the slot to the client.
		_ = s.inv.SetItem(slot, actual.Grow(0))
	} else {
		s.sendItem(item.Stack{}, slot, protocol.WindowIDInventory)
	}
	if c != nil && s.heldSlot != nil && int(*s.heldSlot) == slot {
		s.SendHeldSlot(slot, c, true)
	}
}

// slotAgrees is called when the client and the server agree on hotbar slot.
func (s *Session) slotAgrees(slot int) {
	if s.resync.slot == slot {
		s.resync = slotResync{}
	}
}
