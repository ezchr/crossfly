package session

import (
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// SettingsCommandHandler handles the SettingsCommand packet: the command line a client sends when a setting
// is changed in its settings screen, such as the difficulty or a game rule in World Settings. As BDS, the
// command runs as the player through the normal command system, so its permissions apply. Its output is
// not sent if the client asked to suppress it.
type SettingsCommandHandler struct{}

// Handle ...
func (*SettingsCommandHandler) Handle(p packet.Packet, s *Session, _ *world.Tx, c Controllable) error {
	pk := p.(*packet.SettingsCommand)
	if pk.SuppressOutput {
		s.suppressCommandOutput.Store(true)
		defer s.suppressCommandOutput.Store(false)
	}
	c.ExecuteCommand(pk.CommandLine)
	return nil
}
