package session

import (
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item/inventory"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// OpenVirtualContainer opens an inventory that is not backed by a block, setting the same fields as menu libraries do.
func (s *Session) OpenVirtualContainer(inv *inventory.Inventory) {
	s.openedWindowID.Store(uint32(s.nextWindowID()))
	s.openedPos.Store(&cube.Pos{})
	s.openedWindow.Store(inv)
	s.openedContainerID.Store(protocol.ContainerTypeContainer)
	s.containerOpened.Store(true)
}

// SetVirtualContainer makes the window opened a virtual container with the session ID passed.
func (s *Session) SetVirtualContainer(id uint64) { s.openedVirtual.Store(id) }

// ChunksDirty reports whether the next background tick will send chunks.
func (s *Session) ChunksDirty() bool { return s.chunksDirty.Load() }
