package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/cmd"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
	"golang.org/x/text/language"
)

// cmdUser runs commands by recording them and answering with one line of output.
type cmdUser struct {
	*useUser
	ran []string
}

func (u *cmdUser) ExecuteCommand(line string) {
	u.ran = append(u.ran, line)
	o := &cmd.Output{}
	o.Print("done")
	u.s.SendCommandOutput(o, language.English)
}

// A World Settings change arrives as a SettingsCommand: the command runs as the player, and its output is
// sent only if the client did not ask to suppress it.
func TestSettingsCommandRunsAsPlayer(t *testing.T) {
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, uu *useUser) {
		s.registerHandlers()
		u := &cmdUser{useUser: uu}
		h := &SettingsCommandHandler{}
		count := func() (n int) {
			for _, pk := range written(s) {
				if _, ok := pk.(*packet.CommandOutput); ok {
					n++
				}
			}
			return n
		}
		written(s)
		if err := h.Handle(&packet.SettingsCommand{CommandLine: "/difficulty hard", SuppressOutput: true}, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if n := count(); n != 0 {
			t.Fatalf("%d command outputs sent with output suppressed", n)
		}
		if err := h.Handle(&packet.SettingsCommand{CommandLine: "/gamerule showcoordinates true"}, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if n := count(); n != 1 {
			t.Fatalf("%d command outputs sent, want 1", n)
		}
		if len(u.ran) != 2 || u.ran[0] != "/difficulty hard" || u.ran[1] != "/gamerule showcoordinates true" {
			t.Fatalf("commands run: %q", u.ran)
		}
	})
}
