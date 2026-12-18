package session

import (
	"testing"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// gmUser is a useUser with an operator flag that records game mode changes.
type gmUser struct {
	*useUser
	op bool
}

func (u *gmUser) Operator() bool                { return u.op }
func (u *gmUser) SetGameMode(mode world.GameMode) { u.mode = mode }
func (u *gmUser) Flying() bool                  { return false }
func (u *gmUser) StartFlying()                  {}
func (u *gmUser) FlightSpeed() float64          { return 0.05 }
func (u *gmUser) VerticalFlightSpeed() float64  { return 1 }

// The World Settings screen's own game mode: applied for an operator, sent back for anyone else.
func TestSetPlayerGameTypeFromClient(t *testing.T) {
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, uu *useUser) {
		uu.mode = world.GameModeCreative
		u := &gmUser{useUser: uu}
		h := &SetPlayerGameTypeHandler{}

		written(s)
		if err := h.Handle(&packet.SetPlayerGameType{GameType: packet.GameTypeSurvival}, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if u.mode != world.GameModeCreative {
			t.Fatalf("non-operator changed their game mode to %v", u.mode)
		}
		sentBack := false
		for _, pk := range written(s) {
			if pk, ok := pk.(*packet.SetPlayerGameType); ok && pk.GameType == packet.GameTypeCreative {
				sentBack = true
			}
		}
		if !sentBack {
			t.Fatalf("non-operator was not sent their real game mode")
		}

		u.op = true
		if err := h.Handle(&packet.SetPlayerGameType{GameType: packet.GameTypeSurvival}, s, tx, u); err != nil {
			t.Fatal(err)
		}
		if u.mode != world.GameModeSurvival {
			t.Fatalf("operator's game mode is %v, want survival", u.mode)
		}
	})
}

// The default game mode: changed for an operator only.
func TestSetDefaultGameTypeFromClient(t *testing.T) {
	heldUseTest(t, item.Stack{}, func(tx *world.Tx, s *Session, uu *useUser) {
		w := tx.World()
		w.SetDefaultGameMode(world.GameModeSurvival)
		u := &gmUser{useUser: uu}
		h := &SetDefaultGameTypeHandler{}
		_ = h.Handle(&packet.SetDefaultGameType{GameType: packet.GameTypeCreative}, s, tx, u)
		if w.DefaultGameMode() != world.GameModeSurvival {
			t.Fatalf("non-operator changed the default game mode")
		}
		u.op = true
		_ = h.Handle(&packet.SetDefaultGameType{GameType: packet.GameTypeCreative}, s, tx, u)
		if w.DefaultGameMode() != world.GameModeCreative {
			t.Fatalf("operator could not change the default game mode")
		}
	})
}
