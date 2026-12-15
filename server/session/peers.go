package session

import (
	"slices"

	"github.com/df-mc/dragonfly/server/internal/sliceutil"
	"github.com/df-mc/dragonfly/server/player/skin"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Peer is a player connected through something other than a Bedrock session, such as a Java
// Edition session. Bedrock clients list peers in the player list and show them as real players
// (with their skin) rather than as NPCs.
type Peer struct {
	Handle *world.EntityHandle
	Name   string
	XUID   string
	Skin   skin.Skin
}

// AddPeer shows p to every Bedrock session of the default List, and to sessions that join it
// later, until RemovePeer. Use List.AddPeer for the List of a server.
func AddPeer(p *Peer) { defaultSessions.AddPeer(p) }

// RemovePeer stops listing p in the default List.
func RemovePeer(p *Peer) { defaultSessions.RemovePeer(p) }

// AddPeer shows p to every Bedrock session in the List, and to sessions that join later, until
// RemovePeer.
func (l *List) AddPeer(p *Peer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.s {
		l.sendPeerTo(p, s)
	}
	l.peers = append(l.peers, p)
}

// RemovePeer stops listing p.
func (l *List) RemovePeer(p *Peer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.peers, p) {
		return
	}
	for _, s := range l.s {
		s.entityMutex.Lock()
		delete(s.entities, s.entityRuntimeIDs[p.Handle])
		delete(s.entityRuntimeIDs, p.Handle)
		s.entityMutex.Unlock()
		s.writePacket(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{
			ActionType: protocol.PlayerListActionRemove,
			UUID:       p.Handle.UUID(),
		}}})
	}
	l.peers = sliceutil.DeleteVal(l.peers, p)
}

// sendPeerTo lists p for the session to. l.mu must be held.
func (l *List) sendPeerTo(p *Peer, to *Session) {
	to.entityMutex.Lock()
	to.currentEntityRuntimeID += 1
	runtimeID := to.currentEntityRuntimeID
	to.entityRuntimeIDs[p.Handle] = runtimeID
	to.entities[runtimeID] = p.Handle
	to.entityMutex.Unlock()

	to.writePacket(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{
		ActionType:     protocol.PlayerListActionAdd,
		UUID:           p.Handle.UUID(),
		EntityUniqueID: int64(runtimeID),
		Username:       p.Name,
		XUID:           p.XUID,
		BuildPlatform:  int32(protocol.DeviceUnknown),
		Skin:           skinToProtocol(p.Skin),
	}}})
}

// isPeer reports whether the player with this UUID is a listed peer.
func (l *List) isPeer(id uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.peers, func(p *Peer) bool { return p.Handle.UUID() == id })
}
