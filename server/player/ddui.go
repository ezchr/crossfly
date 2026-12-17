package player

import (
	"errors"

	"github.com/df-mc/dragonfly/server/session"
	"github.com/df-mc/dragonfly/server/world"
)

// Data-Driven UI (DDUI) screens are drawn by Bedrock clients from ddui/root files of a resource pack and
// read their content from data store variables the server sets. See session.ShowDDUIScreen for the
// variable names. Only Bedrock sessions support DDUI: for other players the methods below do nothing
// and ShowDDUIScreen returns false.

// dduiSession is the part of a session that supports DDUI. The Bedrock session implements it.
type dduiSession interface {
	ShowDDUIScreen(screenID string, dataInstance *uint32, closed session.DDUIScreenClosedFunc) uint32
	CloseDDUIScreen(formID uint32)
	CloseAllDDUIScreens()
	ReloadDDUI()
	SetDDUIValues(values map[string]any) error
	RemoveDDUIValues(names ...string)
	HandleDDUIValues(f session.DDUIValueFunc, writable func(name string) bool)
}

// ErrNoDDUI is returned when the player's session cannot show DDUI screens.
var ErrNoDDUI = errors.New("player session does not support data-driven UI")

func (p *Player) ddui() (dduiSession, bool) {
	s, ok := p.s.(dduiSession)
	if !ok || s == session.Nop {
		return nil, false
	}
	return s, true
}

// ShowDDUIScreen shows the DDUI screen screenID ("namespace:name" of a ddui/root file) and returns its
// form ID. dataInstance, if not nil, is passed to the screen as {instanceId}. closed, if not nil, is
// called with the close reason (a packet.DataDrivenScreenCloseReason constant) when the screen closes.
// Set the screen's variables with SetDDUIValues first, so it opens with its content.
func (p *Player) ShowDDUIScreen(screenID string, dataInstance *uint32, closed func(p *Player, tx *world.Tx, formID uint32, reason string)) (uint32, bool) {
	s, ok := p.ddui()
	if !ok {
		return 0, false
	}
	var f session.DDUIScreenClosedFunc
	if closed != nil {
		f = func(formID uint32, reason string, c session.Controllable, tx *world.Tx) {
			if pl, ok := c.(*Player); ok {
				closed(pl, tx, formID, reason)
			}
		}
	}
	return s.ShowDDUIScreen(screenID, dataInstance, f), true
}

// CloseDDUIScreen closes the DDUI screen with the form ID passed.
func (p *Player) CloseDDUIScreen(formID uint32) {
	if s, ok := p.ddui(); ok {
		s.CloseDDUIScreen(formID)
	}
}

// CloseAllDDUIScreens closes every DDUI screen the player has open.
func (p *Player) CloseAllDDUIScreens() {
	if s, ok := p.ddui(); ok {
		s.CloseAllDDUIScreens()
	}
}

// ReloadDDUI makes the client reload its DDUI definitions.
func (p *Player) ReloadDDUI() {
	if s, ok := p.ddui(); ok {
		s.ReloadDDUI()
	}
}

// SetDDUIValues sets data store variables ("<store>.<property>[.<path>]" -> float64, bool or string; Go
// integers are converted). An open screen bound to them updates in place, without reopening.
func (p *Player) SetDDUIValues(values map[string]any) error {
	s, ok := p.ddui()
	if !ok {
		return ErrNoDDUI
	}
	return s.SetDDUIValues(values)
}

// RemoveDDUIValues removes data store variables from the client.
func (p *Player) RemoveDDUIValues(names ...string) {
	if s, ok := p.ddui(); ok {
		s.RemoveDDUIValues(names...)
	}
}

// HandleDDUIValues sets the function called when the player's client writes a data store variable from
// a DDUI control (a switch, slider, dropdown, text field or a button's click counter). writable, if not
// nil, limits which variables the client may write. Pass a nil f to stop.
func (p *Player) HandleDDUIValues(f func(p *Player, tx *world.Tx, name string, value any), writable func(name string) bool) {
	s, ok := p.ddui()
	if !ok {
		return
	}
	if f == nil {
		s.HandleDDUIValues(nil, nil)
		return
	}
	s.HandleDDUIValues(func(name string, value any, c session.Controllable, tx *world.Tx) {
		if pl, ok := c.(*Player); ok {
			f(pl, tx, name, value)
		}
	}, writable)
}
