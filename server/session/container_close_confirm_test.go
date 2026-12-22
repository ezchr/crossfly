package session

import (
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// closeUser is a Controllable whose temporary slots are empty.
type closeUser struct{ Controllable }

func (closeUser) MoveItemsToInventory()                             {}
func (closeUser) Position() mgl64.Vec3                              { return mgl64.Vec3{} }
func (closeUser) RidingEntity(tx *world.Tx) (entity.Rideable, bool) { return nil, false }

// closesWritten counts the ContainerClose packets in pks and returns the last one.
func closesWritten(pks []packet.Packet) (n int, last *packet.ContainerClose) {
	for _, pk := range pks {
		if c, ok := pk.(*packet.ContainerClose); ok {
			n, last = n+1, c
		}
	}
	return
}

// Every close of the client's gets a reply, also one for a window the server just closed itself: a
// client that closed it at the same moment waits for the reply and opens nothing until it comes.
func TestContainerCloseAlwaysReplied(t *testing.T) {
	anvilSessionTest(t, func(tx *world.Tx, s *Session, _ *ItemStackRequestHandler) {
		h := &ContainerCloseHandler{}
		u := closeUser{}
		for _, serverClosed := range []bool{false, true} {
			s.openedWindowID.Store(5)
			s.containerOpened.Store(!serverClosed)
			if serverClosed {
				s.writePacket(&packet.ContainerClose{WindowID: 5, ServerSide: true})
			}
			written(s)
			if err := h.Handle(&packet.ContainerClose{WindowID: 5}, s, tx, u); err != nil {
				t.Fatal(err)
			}
			n, last := closesWritten(written(s))
			if n != 1 || last.WindowID != 5 || last.ServerSide {
				t.Fatalf("closed by the server first: %v: answered with %d packets, last %+v", serverClosed, n, last)
			}
		}
	})
}

// A client asking for its inventory while the server has a window open for it never opened that
// window: the server drops it, answers the close it may have missed and opens the inventory.
func TestInventoryRequestDropsUnopenedWindow(t *testing.T) {
	anvilSessionTest(t, func(tx *world.Tx, s *Session, _ *ItemStackRequestHandler) {
		s.writePacket(&packet.ContainerOpen{WindowID: 7})
		s.openedWindowID.Store(7)
		s.containerOpened.Store(true)
		s.openedPos.Store(&cube.Pos{0, 100, 0})
		s.windowOpenedAt.Store(time.Now().Add(-2 * time.Second).UnixNano())
		written(s)
		if err := (&InteractHandler{}).Handle(&packet.Interact{ActionType: packet.InteractActionOpenInventory}, s, tx, closeUser{}); err != nil {
			t.Fatal(err)
		}
		pks := written(s)
		if n, last := closesWritten(pks); n != 1 || last.WindowID != 7 || last.ServerSide || s.containerOpened.Load() {
			t.Fatalf("%d closes, last %+v, window still open: %v", n, last, s.containerOpened.Load())
		}
		if o, ok := pks[len(pks)-1].(*packet.ContainerOpen); !ok || o.WindowID != 0 {
			t.Fatalf("the inventory did not open: %+v", pks)
		}
	})
}
