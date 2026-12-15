package session

import (
	"time"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// swapOffhandWindow is how close together two swap requests are taken as the same key press: the
// client may report one press both as a PlayerAuthInput flag and as a PlayerAction.
const swapOffhandWindow = 40 * time.Millisecond

// swapOffhand swaps the main hand and off hand items, as the swap key does with Bedrock's Off-hand
// Parity experiment on. As BDS (Player swap of main hand and off hand items, 26.70.3), nothing
// happens for a spectator or when both hands are empty. With the experiment, any item may be held in
// the off hand.
func (s *Session) swapOffhand(c Controllable) {
	if !s.offhandParity || c.GameMode() == world.GameModeSpectator {
		return
	}
	if now := time.Now(); now.Sub(s.lastOffhandSwap) < swapOffhandWindow {
		return
	} else {
		s.lastOffhandSwap = now
	}
	main, off := c.HeldItems()
	if main.Empty() && off.Empty() {
		return
	}
	c.SetHeldItems(off, main)
}

// holdsInOffHand reports whether a transaction the client made with its off hand item matches the
// server: the hotbar slot is the held slot and the off hand holds the same kind of item. If not, the
// off hand is sent again.
func (s *Session) holdsInOffHand(hotbarSlot int32, claimed protocol.ItemStack, c Controllable) bool {
	_, off := c.HeldItems()
	if s.heldSlot != nil && int(hotbarSlot) == int(*s.heldSlot) {
		it := stackToItem(s.br, claimed)
		if (it.Empty() && claimed.NetworkID != 0) || sameItemKind(it, off) {
			return true
		}
	}
	s.conf.Log.Debug("use item: client used an off hand item the server does not have", "client-held", stackToItem(s.br, claimed).String(), "server-held", off.String())
	s.sendInv(s.offHand, protocol.WindowIDOffHand)
	return false
}

// isShield reports whether the stack holds a shield.
func isShield(s item.Stack) bool {
	_, ok := s.Item().(item.Shield)
	return ok
}
