package session

import (
	"fmt"
	"time"

	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// InteractHandler handles the packet.Interact.
type InteractHandler struct{}

// Handle ...
func (h *InteractHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.Interact)
	pos := c.Position()

	switch pk.ActionType {
	case packet.InteractActionMouseOverEntity:
		if h, ok := c.(interface {
			HoverEntity(tx *world.Tx, e world.Entity)
		}); ok {
			var target world.Entity
			if handle, ok := s.entityFromRuntimeID(pk.TargetEntityRuntimeID); ok {
				target, _ = handle.Entity(tx)
			}
			h.HoverEntity(tx, target)
		}
	case packet.InteractActionOpenInventory:
		if s.openVehicleInventory(tx, c) {
			// Riding a horse, the inventory key opens the horse's window (mob_container.go).
			return nil
		}
		if !s.invOpened.CompareAndSwap(false, true) {
			// When there is latency, this might end up being sent multiple times. If we send a ContainerOpen
			// multiple times, the client crashes. A request a second or more after the last open is
			// not that: the client closed its inventory without a ContainerClose the server saw, and
			// would otherwise never get it open again (an iOS player, 2026-11-19).
			if at := s.invOpenedAt.Load(); at == 0 || time.Since(time.Unix(0, at)) < time.Second {
				return nil
			}
			s.answerClose(0)
		}
		if s.containerOpened.Load() && time.Since(time.Unix(0, s.windowOpenedAt.Load())) > time.Second {
			// A client with a window open cannot ask for its inventory: it never opened the window, or
			// closed it without the server seeing that.
			window := byte(s.openedWindowID.Load())
			s.closeCurrentContainer(tx, true)
			s.answerClose(window)
		}
		s.invOpenedAt.Store(time.Now().UnixNano())
		s.writePacket(&packet.ContainerOpen{
			WindowID:                0,
			ContainerType:           0xff,
			ContainerEntityUniqueID: -1,
			ContainerPosition: protocol.BlockPos{
				int32(pos[0]),
				int32(pos[1]),
				int32(pos[2]),
			},
		})
	case packet.InteractActionLeaveVehicle:
		if !entity.LocksRiders(tx, c) {
			c.DismountEntity(tx)
			break
		}
		// The client gets off by itself before asking (the sneak key, the touch dismount button):
		// refused, it is put back on, which sends it the seat again.
		if rideable, ok := c.RidingEntity(tx); ok {
			seat := c.SeatIndex()
			c.DismountEntity(tx)
			c.MountEntity(tx, rideable, seat)
		}
	default:
		return fmt.Errorf("unexpected interact packet action %v", pk.ActionType)
	}
	return nil
}

// answerClose answers a ContainerClose of the client's that the server may have missed. A client
// waiting for that answer opens no window until it comes; one that is not waiting ignores it.
func (s *Session) answerClose(window byte) {
	s.writePacket(&packet.ContainerClose{WindowID: window})
}
