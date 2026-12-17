package session

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Data-Driven UI (DDUI): the client draws a screen that a resource pack defines (ddui/root files), and the
// screen reads its texts and values from a data store the server fills. Every variable is one flat name,
// "<store>.<property>[.<path>]" (for example "myserver.shop.money" or "myserver.shop.rows[2].label"), that
// holds a number, a bool or a string. The client writes the variables its controls change (a switch, a
// slider, a text field, a button's click counter) back to the server.

// DDUIScreenClosedFunc is called when a DDUI screen shown with ShowDDUIScreen closes. Reason is one of
// the packet.DataDrivenScreenCloseReason constants.
type DDUIScreenClosedFunc func(formID uint32, reason string, c Controllable, tx *world.Tx)

// DDUIValueFunc is called when the client changes a data store variable. Value is a float64, a bool or
// a string.
type DDUIValueFunc func(name string, value any, c Controllable, tx *world.Tx)

// dduiState is the DDUI state of one session: its open screens and the variables it has defined.
type dduiState struct {
	mu      sync.Mutex
	nextID  atomic.Uint32
	screens map[uint32]DDUIScreenClosedFunc
	// counts holds the last update count of every variable defined on the client. A variable that is
	// not in it is defined with a change record first; later writes are update records with a higher
	// count, because the client drops an update whose count is lower than the one it knows.
	counts   map[string]uint32
	onValue  DDUIValueFunc
	writable func(name string) bool
}

// ShowDDUIScreen shows the DDUI screen screenID (a "namespace:name" identifier of a ddui/root file in a
// resource pack of the client) and returns the form ID that closes it. If dataInstance is not nil, the
// screen gets it as its {instanceId}. closed, if not nil, is called once when the screen closes.
func (s *Session) ShowDDUIScreen(screenID string, dataInstance *uint32, closed DDUIScreenClosedFunc) uint32 {
	d := &s.ddui
	id := d.nextID.Add(1)
	d.mu.Lock()
	if d.screens == nil {
		d.screens = make(map[uint32]DDUIScreenClosedFunc)
	}
	d.screens[id] = closed
	d.mu.Unlock()

	pk := &packet.ClientBoundDataDrivenUIShowScreen{ScreenID: screenID, FormID: id}
	if dataInstance != nil {
		pk.DataInstanceID = protocol.Option(*dataInstance)
	}
	s.writePacket(pk)
	return id
}

// CloseDDUIScreen closes the DDUI screen with the form ID passed. The client answers with a closed event
// (reason "programmaticclose").
func (s *Session) CloseDDUIScreen(formID uint32) {
	s.writePacket(&packet.ClientBoundDataDrivenUICloseScreen{FormID: protocol.Option(formID)})
}

// CloseAllDDUIScreens closes every DDUI screen the client has open.
func (s *Session) CloseAllDDUIScreens() {
	s.writePacket(&packet.ClientBoundDataDrivenUICloseScreen{})
}

// ReloadDDUI makes the client reload its DDUI definitions.
func (s *Session) ReloadDDUI() {
	s.writePacket(&packet.ClientBoundDataDrivenUIReload{})
}

// SetDDUIValues sets data store variables on the client, all in one packet. Values must be float64 (any
// Go integer or float32 is converted), bool or string. A screen that is open updates in place.
func (s *Session) SetDDUIValues(values map[string]any) error {
	if len(values) == 0 {
		return nil
	}
	entries := make([]protocol.DataStoreChangeEntry, 0, len(values))
	d := &s.ddui
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.counts == nil {
		d.counts = make(map[string]uint32)
	}
	for name, v := range values {
		val, err := dduiValue(v)
		if err != nil {
			return fmt.Errorf("ddui variable %q: %w", name, err)
		}
		if strings.Count(name, ".") < 1 {
			return fmt.Errorf("ddui variable %q: name must be <store>.<property>[.<path>]", name)
		}
		count, defined := d.counts[name]
		count++
		d.counts[name] = count
		if !defined {
			entries = append(entries, protocol.DataStoreChangeEntry{
				ChangeType: protocol.DataStoreChangeTypeChange,
				Change:     protocol.DataStoreChange{VariableName: name, UpdateCount: count, NewValue: val},
			})
			continue
		}
		entries = append(entries, protocol.DataStoreChangeEntry{
			ChangeType: protocol.DataStoreChangeTypeUpdate,
			Update:     protocol.DataStoreUpdate{VariableName: name, Value: val, UpdateCount: count},
		})
	}
	for len(entries) > 0 {
		// The client takes at most 500 records per packet.
		n := min(len(entries), 500)
		s.writePacket(&packet.ClientBoundDataStore{Updates: entries[:n]})
		entries = entries[n:]
	}
	return nil
}

// RemoveDDUIValues removes data store variables from the client.
func (s *Session) RemoveDDUIValues(names ...string) {
	if len(names) == 0 {
		return
	}
	entries := make([]protocol.DataStoreChangeEntry, 0, len(names))
	d := &s.ddui
	d.mu.Lock()
	for _, name := range names {
		delete(d.counts, name)
		entries = append(entries, protocol.DataStoreChangeEntry{
			ChangeType: protocol.DataStoreChangeTypeRemoval,
			Removal:    protocol.DataStoreRemoval{VariableName: name},
		})
	}
	d.mu.Unlock()
	for len(entries) > 0 {
		n := min(len(entries), 500)
		s.writePacket(&packet.ClientBoundDataStore{Updates: entries[:n]})
		entries = entries[n:]
	}
}

// HandleDDUIValues sets the function called when the client writes a data store variable. writable, if
// not nil, decides which variables the client may write; writes to other variables are dropped. Passing
// a nil f drops all client writes.
func (s *Session) HandleDDUIValues(f DDUIValueFunc, writable func(name string) bool) {
	s.ddui.mu.Lock()
	s.ddui.onValue, s.ddui.writable = f, writable
	s.ddui.mu.Unlock()
}

func dduiValue(v any) (protocol.DataStoreValue, error) {
	switch v := v.(type) {
	case bool:
		return protocol.DataStoreValue{ControlType: protocol.DataStoreControlBoolean, BoolValue: v}, nil
	case string:
		return protocol.DataStoreValue{ControlType: protocol.DataStoreControlString, StringValue: v}, nil
	case float64:
		return protocol.DataStoreValue{ControlType: protocol.DataStoreControlDouble, DoubleValue: v}, nil
	case float32:
		return dduiValue(float64(v))
	case int:
		return dduiValue(float64(v))
	case int8:
		return dduiValue(float64(v))
	case int16:
		return dduiValue(float64(v))
	case int32:
		return dduiValue(float64(v))
	case int64:
		return dduiValue(float64(v))
	case uint:
		return dduiValue(float64(v))
	case uint8:
		return dduiValue(float64(v))
	case uint16:
		return dduiValue(float64(v))
	case uint32:
		return dduiValue(float64(v))
	case uint64:
		return dduiValue(float64(v))
	}
	return protocol.DataStoreValue{}, fmt.Errorf("unsupported value type %T", v)
}

func dduiGoValue(v protocol.DataStoreValue) any {
	switch v.ControlType {
	case protocol.DataStoreControlBoolean:
		return v.BoolValue
	case protocol.DataStoreControlString:
		return v.StringValue
	default:
		return v.DoubleValue
	}
}

// ServerBoundDataStoreHandler handles the variables a client writes from a DDUI screen.
type ServerBoundDataStoreHandler struct{}

// Handle ...
func (ServerBoundDataStoreHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.ServerBoundDataStore)
	name := pk.Update.VariableName
	d := &s.ddui
	d.mu.Lock()
	f, writable := d.onValue, d.writable
	if f != nil && (writable == nil || writable(name)) {
		// Keep counting from the client's count, so the next server write is not taken as stale.
		if d.counts == nil {
			d.counts = make(map[string]uint32)
		}
		if pk.Update.UpdateCount > d.counts[name] {
			d.counts[name] = pk.Update.UpdateCount
		}
	} else {
		f = nil
	}
	d.mu.Unlock()
	if f != nil {
		f(name, dduiGoValue(pk.Update.Value), c, tx)
	}
	return nil
}

// ServerBoundDataDrivenScreenClosedHandler handles a DDUI screen closing on the client.
type ServerBoundDataDrivenScreenClosedHandler struct{}

// Handle ...
func (ServerBoundDataDrivenScreenClosedHandler) Handle(p packet.Packet, s *Session, tx *world.Tx, c Controllable) error {
	pk := p.(*packet.ServerBoundDataDrivenScreenClosed)
	d := &s.ddui
	d.mu.Lock()
	f, ok := d.screens[pk.FormID]
	delete(d.screens, pk.FormID)
	d.mu.Unlock()
	if ok && f != nil {
		f(pk.FormID, pk.CloseReason, c, tx)
	}
	return nil
}
