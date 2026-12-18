package session

import (
	"time"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// swapOffhandWindow is how close together two swap requests are taken as the same key press: the
// client may report one press both as a PlayerAuthInput flag and as a PlayerAction.
const swapOffhandWindow = 250 * time.Millisecond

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

// swapByEquipment handles the swap key as a 1.26.70 client with the Off-hand Parity experiment sends it: a
// MobEquipment for the held slot that now holds the off hand item, followed by one for the off hand (window
// 119) that holds the main hand item, without a swap flag or PlayerAction. It reports whether the packet was
// such a swap.
func (s *Session) swapByEquipment(slot int, claimed item.Stack, c Controllable) bool {
	if !s.offhandParity || s.heldSlot == nil || slot != int(*s.heldSlot) {
		return false
	}
	main, off := c.HeldItems()
	if main.Equal(claimed) || !claimed.Equal(off) || (main.Empty() && off.Empty()) {
		return false
	}
	s.swapOffhand(c)
	return true
}

// resendHands sends the held hotbar slot and the off hand slot as the server has them. An unchanged
// stack keeps its stack network ID, so the client takes it for no change and nothing bounces.
func (s *Session) resendHands(c Controllable) {
	if s.heldSlot != nil && s.inv != nil {
		slot := int(*s.heldSlot)
		if it, err := s.inv.Item(slot); err == nil {
			s.sendItem(it, slot, protocol.WindowIDInventory)
		}
	}
	if s.offHand != nil {
		if it, err := s.offHand.Item(0); err == nil {
			s.sendItem(it, 0, protocol.WindowIDOffHand)
		}
	}
}

// holdsInOffHand reports whether a transaction the client made with its off hand item matches the
// server: the hotbar slot is the held slot and the off hand holds the same kind of item. If not, the
// off hand is sent again.
func (s *Session) holdsInOffHand(hotbarSlot int32, claimed protocol.ItemStack, c Controllable) bool {
	if hotbarSlot >= 0 && hotbarSlot <= 8 && s.heldSlot != nil && int(hotbarSlot) != int(*s.heldSlot) {
		// The client selected another hotbar slot than the server has: take the client's, as
		// VerifyAndSetHeldSlot does for main hand transactions.
		s.changingSlot.Store(true)
		_ = c.SetHeldSlot(int(hotbarSlot))
		s.changingSlot.Store(false)
	}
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
