package session

import (
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// SetPlayerGameTypeHandler handles the SetPlayerGameType packet a client sends when the player changes
// their own game mode in the World Settings screen. As BDS, the change is applied only for an operator;
// anyone else is sent their real game mode back, so the client's screen reverts.
type SetPlayerGameTypeHandler struct{}

// Handle ...
func (*SetPlayerGameTypeHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.SetPlayerGameType)
	mode, ok := gameModeFromType(pk.GameType, tx.World())
	if !ok || !c.Operator() {
		s.SendGameMode(c)
		return nil
	}
	c.SetGameMode(mode)
	return nil
}

// SetDefaultGameTypeHandler handles the SetDefaultGameType packet a client sends when the default game mode
// is changed in the World Settings screen. As BDS, the world's default game mode changes only for an
// operator; anyone else is sent the world's real default back.
type SetDefaultGameTypeHandler struct{}

// Handle ...
func (*SetDefaultGameTypeHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.SetDefaultGameType)
	w := tx.World()
	if mode, ok := gameModeFromType(pk.GameType, w); ok && pk.GameType != packet.GameTypeDefault && c.Operator() {
		w.SetDefaultGameMode(mode)
		return nil
	}
	s.writePacket(&packet.SetDefaultGameType{GameType: gameTypeFromMode(w.DefaultGameMode())})
	return nil
}

// gameModeFromType returns the game mode for a game type the client sent.
func gameModeFromType(t int32, w *world.World) (world.GameMode, bool) {
	switch t {
	case packet.GameTypeSurvival:
		return world.GameModeSurvival, true
	case packet.GameTypeCreative:
		return world.GameModeCreative, true
	case packet.GameTypeAdventure:
		return world.GameModeAdventure, true
	case packet.GameTypeSpectator:
		return world.GameModeSpectator, true
	case packet.GameTypeDefault:
		return w.DefaultGameMode(), true
	}
	return nil, false
}
