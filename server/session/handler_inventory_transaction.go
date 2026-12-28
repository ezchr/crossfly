package session

import (
	"fmt"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/event"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"math"
)

// InventoryTransactionHandler handles the InventoryTransaction packet.
type InventoryTransactionHandler struct{}

// Handle ...
func (h *InventoryTransactionHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) (err error) {
	pk := p.(*packet.InventoryTransaction)

	if len(pk.LegacySetItemSlots) > 2 {
		return fmt.Errorf("too many slot sync requests in inventory transaction")
	}

	defer func() {
		// The client has requested the server to resend the specified slots even if they haven't changed server-side.
		// Handling these requests is necessary to ensure the client's inventory remains in sync with the server.
		for _, slot := range pk.LegacySetItemSlots {
			if len(slot.Slots) > 2 {
				err = fmt.Errorf("too many slots in slot sync request")
				return
			}
			switch slot.ContainerID {
			case protocol.ContainerOffhand:
				s.sendInv(s.offHand, protocol.WindowIDOffHand)
			case protocol.ContainerInventory:
				for _, slot := range slot.Slots {
					if i, err := s.inv.Item(int(slot)); err == nil {
						s.sendItem(i, int(slot), protocol.WindowIDInventory)
					}
				}
			}
		}
	}()

	switch data := pk.TransactionData.(type) {
	case *protocol.NormalTransactionData:
		h.resendInventories(s)
		// Always resend inventories with normal transactions. Most of the time we do not use these
		// transactions, so we're best off making sure the client and server stay in sync.
		if err := h.handleNormalTransaction(pk, s, tx, c); err != nil {
			s.conf.Log.Debug("process packet: InventoryTransaction: verify Normal transaction actions: " + err.Error())
		}
		return
	case *protocol.MismatchTransactionData:
		// Just resend the inventory and don't do anything.
		h.resendInventories(s)
		return
	case *protocol.UseItemOnEntityTransactionData:
		if data.Hand == protocol.HandSlotOffHand {
			if !s.offhandParity || !s.holdsInOffHand(data.HotBarSlot, data.HeldItem.Stack, c) {
				s.resendHands(c)
				return nil
			}
			c.UseOffHand(func() { err = h.handleUseItemOnEntityTransaction(data, s, tx, c) })
			return
		}
		if data.Hand != protocol.HandSlotMainHand {
			return fmt.Errorf("invalid hand %d in entity interaction", data.Hand)
		}
		if err = s.verifyUseSlot(int(data.HotBarSlot), stackToItem(s.br, data.HeldItem.Stack), c); err != nil {
			return
		}
		return h.handleUseItemOnEntityTransaction(data, s, tx, c)
	case *protocol.UseItemTransactionData:
		s.conf.Log.Debug("use item transaction", "action", data.ActionType, "trigger", data.TriggerType, "hand", data.Hand, "hotbar-slot", data.HotBarSlot, "selected", s.selectedSlot(), "client-held", stackToItem(s.br, data.HeldItem.Stack).String(), "prediction", data.ClientPrediction)
		if data.Hand == protocol.HandSlotOffHand && s.offhandParity && data.ActionType == protocol.UseItemActionBreakBlock {
			// A 1.26.70 client names the off hand (slot 0, the off hand item) for some block breaks. The
			// slot is the off hand's own slot, not a hotbar selection: the block is broken, the selected
			// hotbar slot stays.
			return h.handleUseItemTransaction(data, s, tx, c)
		}
		if s.offhandParity && data.ActionType != protocol.UseItemActionBreakBlock &&
			(data.Hand == protocol.HandSlotOffHand || s.usesOffHandItem(data.HotBarSlot, data.HeldItem.Stack, c)) {
			if !s.holdsInOffHand(data.HotBarSlot, data.HeldItem.Stack, c) {
				s.resendClickedBlocks(tx, c, cube.Pos{int(data.BlockPosition[0]), int(data.BlockPosition[1]), int(data.BlockPosition[2])}, cube.Face(data.BlockFace))
				s.resendHands(c)
				return nil
			}
			if _, off := c.HeldItems(); isShield(off) {
				// A shield in the off hand is raised through the existing off hand shield handling.
				return h.handleUseItemTransaction(data, s, tx, c)
			}
			c.UseOffHand(func() { err = h.handleUseItemTransaction(data, s, tx, c) })
			return
		}
		if err = s.verifyUseSlot(int(data.HotBarSlot), stackToItem(s.br, data.HeldItem.Stack), c); err != nil {
			return
		}
		return h.handleUseItemTransaction(data, s, tx, c)
	case *protocol.ReleaseItemTransactionData:
		if data.Hand == protocol.HandSlotOffHand {
			if !s.offhandParity {
				s.resendHands(c)
				return nil
			}
			c.UseOffHand(func() { err = h.handleReleaseItemTransaction(s, c) })
			return
		}
		if data.Hand != protocol.HandSlotMainHand {
			return fmt.Errorf("invalid hand %d in item release", data.Hand)
		}
		if err = s.verifyUseSlot(int(data.HotBarSlot), stackToItem(s.br, data.HeldItem.Stack), c); err != nil {
			return
		}
		return h.handleReleaseItemTransaction(s, c)
	}
	return fmt.Errorf("unhandled inventory transaction type %T", pk.TransactionData)
}

// resendInventories resends all inventories of the player.
func (h *InventoryTransactionHandler) resendInventories(s *Session) {
	s.sendInv(s.inv, protocol.WindowIDInventory)
	s.sendInv(s.ui, protocol.WindowIDUI)
	s.sendInv(s.offHand, protocol.WindowIDOffHand)
	s.sendInv(s.armour.Inventory(), protocol.WindowIDArmour)
}

// handleNormalTransaction validates and handles an item drop transaction, refreshing held item state if needed.
func (h *InventoryTransactionHandler) handleNormalTransaction(pk *packet.InventoryTransaction, s *Session, tx *world.Tx, c Controllable) error {
	if len(pk.Actions) != 2 {
		return fmt.Errorf("expected two actions for dropping an item, got %d", len(pk.Actions))
	}

	var (
		slot     int
		count    int
		expected item.Stack
	)
	for _, action := range pk.Actions {
		windowID, hasWindowID := action.WindowID.Value()
		switch {
		case action.SourceType == protocol.InventoryActionSourceWorld && action.InventorySlot == 0:
			if old := stackToItem(s.br, action.OldItem.Stack); !old.Empty() {
				return fmt.Errorf("unexpected non-empty old item in transaction action: %#v", action.OldItem)
			}
			count = int(action.NewItem.Stack.Count)
		case action.SourceType == protocol.InventoryActionSourceContainer && hasWindowID && windowID == protocol.WindowIDInventory:
			if expected = stackToItem(s.br, action.OldItem.Stack); expected.Empty() {
				return fmt.Errorf("unexpected empty old item in transaction action: %#v", action.OldItem)
			}
			slot = int(action.InventorySlot)
		default:
			return fmt.Errorf("unexpected action type in drop item transaction")
		}
	}

	actual, _ := s.inv.Item(slot)
	if count < 1 {
		return fmt.Errorf("expected at least one item to be dropped, got %d", count)
	}
	if count > actual.Count() {
		return fmt.Errorf("tried to throw %v items, but held only %v in slot", count, actual.Count())
	}
	if !equalsClientItem(expected, actual) {
		return fmt.Errorf("different item thrown than held in slot: %#v was thrown but held %#v", expected, actual)
	}

	// Explicitly don't re-use the thrown variable. This item was supplied by the user, and if some
	// logic in the Comparable() method was flawed, users would be able to cheat with item properties.
	// Only grow or shrink the held item to prevent any such issues.
	res := actual.Grow(count - actual.Count())
	if err := call(event.C(inventory.Holder(c)), int(*s.heldSlot), res, s.inv.Handler().HandleDrop); err != nil {
		return err
	}

	n := c.Drop(res)
	_ = s.inv.SetItem(slot, actual.Grow(-n))
	if s.heldItemSlot(s.inv, slot) {
		s.updateHeldItemState(tx)
	}
	return nil
}

// handleUseItemOnEntityTransaction ...
func (h *InventoryTransactionHandler) handleUseItemOnEntityTransaction(data *protocol.UseItemOnEntityTransactionData, s *Session, tx *world.Tx, c Controllable) error {
	if !finiteVec32(data.ClickedPosition) {
		return nil
	}
	s.clearShieldUsePending()
	s.swingingArm.Store(true)
	defer s.swingingArm.Store(false)

	if data.TargetEntityRuntimeID == selfEntityRuntimeID {
		return fmt.Errorf("invalid entity interaction: players cannot interact with themselves")
	}

	handle, ok := s.entityFromRuntimeID(data.TargetEntityRuntimeID)
	if !ok {
		// In some cases, for example when a falling block entity solidifies, latency may allow attacking an entity that
		// no longer exists server side. This is expected, so we shouldn't kick the player.
		s.conf.Log.Debug("invalid entity interaction: no entity with runtime ID", "ID", data.TargetEntityRuntimeID)
		return nil
	}
	e, ok := handle.Entity(tx)
	if !ok {
		s.conf.Log.Debug("invalid entity interaction: entity is not in the same world (anymore)", "ID", data.TargetEntityRuntimeID)
		return nil
	}
	var valid bool
	switch data.ActionType {
	case protocol.UseItemOnEntityActionInteract:
		if at, ok := c.(interface {
			UseItemOnEntityAt(e world.Entity, clickPos mgl64.Vec3) bool
		}); ok {
			valid = at.UseItemOnEntityAt(e, vec32To64(data.ClickedPosition))
		} else {
			valid = c.UseItemOnEntity(e)
		}
		if rideable, ok := e.(entity.Rideable); ok {
			if valid {
				if nextSeatIndex, ok := rideable.NextFreeSeatIndex(vec32To64(data.ClickedPosition)); ok {
					before := c.RidingEntityHandle()
					c.MountEntity(tx, rideable, nextSeatIndex)
					if after := c.RidingEntityHandle(); after == rideable.H() && before != after {
						// The client does not swing its own arm when getting on an entity, so it is sent the swing too.
						s.swingingArm.Store(false)
						c.SwingArm()
					}
				}
			}
		}
	case protocol.UseItemOnEntityActionAttack:
		valid = c.AttackEntity(e)
	default:
		return fmt.Errorf("unhandled UseItemOnEntity ActionType %v", data.ActionType)
	}
	if !valid {
		slot := int(*s.heldSlot)
		it, _ := s.inv.Item(slot)
		s.sendItem(it, slot, protocol.WindowIDInventory)
	}
	return nil
}

// handleUseItemTransaction ...
func (h *InventoryTransactionHandler) handleUseItemTransaction(data *protocol.UseItemTransactionData, s *Session, tx *world.Tx, c Controllable) error {
	if !finiteVec32(data.ClickedPosition) {
		return nil
	}
	pos := cube.Pos{int(data.BlockPosition[0]), int(data.BlockPosition[1]), int(data.BlockPosition[2])}
	if data.ClientPrediction == protocol.ClientPredictionSuccess || data.ActionType == protocol.UseItemActionBreakBlock {
		// Suppress echoing the swing animation only when the client has already predicted it locally.
		s.swingingArm.Store(true)
		defer s.swingingArm.Store(false)
	}

	// The client predicts the use itself. Afterwards, only the hands are sent back, so a use the server
	// refused or changed is corrected, without resending every inventory: a whole inventory sent on
	// each click overwrote the client's prediction and made every hotbar slot bounce.
	defer s.resendHands(c)
	// Any UseItem transaction settles a shield use already handled through auth input.
	shieldUseHandled := s.consumeShieldUsePending(c)

	switch data.ActionType {
	case protocol.UseItemActionBreakBlock:
		c.BreakBlock(pos)
	case protocol.UseItemActionClickBlock:
		// The face is only meaningful, and thus only validated, when a block is clicked.
		face, err := faceFromProtocol(data.BlockFace)
		if err != nil {
			return err
		}
		if !s.holdsClaimedItem(data, c) {
			s.resendClickedBlocks(tx, c, pos, face)
			return nil
		}
		clickPos, ok := parseClickedPosition(data.ClickedPosition)
		if !ok {
			s.conf.Log.Debug("process packet: InventoryTransaction: clicked position is not finite", "pos", fmt.Sprint(data.ClickedPosition))
			return nil
		}
		c.UseItemOnBlock(pos, face, clickPos)
	case protocol.UseItemActionClickAir:
		if !shieldUseHandled && s.holdsClaimedItem(data, c) {
			c.UseItem()
		}
	case protocol.UseItemActionUseAsAttack:
		if !c.UseItemAsAttack() {
			slot := int(*s.heldSlot)
			it, _ := s.inv.Item(slot)
			s.sendItem(it, slot, protocol.WindowIDInventory)
		}
	default:
		return fmt.Errorf("unhandled UseItem ActionType %v", data.ActionType)
	}
	return nil
}

// holdsClaimedItem reports whether the main hand holds the kind of item the client says it used: both
// empty, or the same item with the same metadata (count and durability may differ). If not, the client's
// view of the slot is out of date, for example an empty hand while the server still has a block there.
// The item is then not used, and the slot is sent again as a new stack so that the client takes it.
func (s *Session) holdsClaimedItem(data *protocol.UseItemTransactionData, c Controllable) bool {
	claimed := stackToItem(s.br, data.HeldItem.Stack)
	if claimed.Empty() && data.HeldItem.Stack.NetworkID != 0 {
		// An item the server could not read: not taken as a claim either way.
		return true
	}
	held, _ := c.HeldItems()
	if sameItemKind(claimed, held) {
		return true
	}
	// verifySlot (VerifyAndSetHeldSlot, run before this) already sent the slot back to the client.
	s.conf.Log.Debug("use item: client used an item the server does not have in that hand", "client-held", claimed.String(), "server-held", held.String())
	return false
}

// sameItemKind reports whether a and b are both empty, or both the same item with the same metadata.
func sameItemKind(a, b item.Stack) bool {
	if a.Empty() || b.Empty() {
		return a.Empty() == b.Empty()
	}
	name, meta := a.Item().EncodeItem()
	name2, meta2 := b.Item().EncodeItem()
	return name == name2 && meta == meta2
}

// resendClickedBlocks sends the clicked block and the one next to it on the clicked face again, for a click
// the server did not act on: the client may have shown a block placed there.
func (s *Session) resendClickedBlocks(tx *world.Tx, c Controllable, pos cube.Pos, face cube.Face) {
	if pos.Vec3Centre().Sub(c.Position()).Len() > 32 {
		return
	}
	for _, p := range []cube.Pos{pos, pos.Side(face)} {
		if p.OutOfBounds(tx.Range()) {
			continue
		}
		b := tx.Block(p)
		s.ViewBlockUpdate(p, b, 0)
		if _, ok := b.(world.LiquidDisplacer); ok {
			liq, _ := tx.Liquid(p)
			s.ViewBlockUpdate(p, liq, 1)
		}
	}
}

// parseClickedPosition converts a clicked position, relative to the block clicked, to a mgl64.Vec3 with values in the
// range 0-1. It returns false if any of the values are NaN or infinite.
func parseClickedPosition(pos mgl32.Vec3) (mgl64.Vec3, bool) {
	clickPos := vec32To64(pos)
	for i, v := range clickPos {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return mgl64.Vec3{}, false
		}
		// Positions outside the block are normal: While building a row, they stay relative to the first block clicked,
		// and some blocks, such as open shulker boxes, are larger than one block.
		clickPos[i] = mgl64.Clamp(v, 0, 1)
	}
	return clickPos, true
}

// handleReleaseItemTransaction ...
func (h *InventoryTransactionHandler) handleReleaseItemTransaction(s *Session, c Controllable) error {
	s.clearShieldUsePending()
	c.ReleaseItem()
	return nil
}
