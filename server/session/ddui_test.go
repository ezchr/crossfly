package session

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func dataStoreRecords(t *testing.T, s *Session) []protocol.DataStoreChangeEntry {
	t.Helper()
	var out []protocol.DataStoreChangeEntry
	for _, pk := range written(s) {
		if d, ok := pk.(*packet.ClientBoundDataStore); ok {
			out = append(out, d.Updates...)
		}
	}
	return out
}

// A variable is defined once with a change record, then updated with rising counts; a client write
// raises the count the server continues from.
func TestDDUIValueCounts(t *testing.T) {
	s := newTestSession()
	if err := s.SetDDUIValues(map[string]any{"a.b.n": 3}); err != nil {
		t.Fatal(err)
	}
	r := dataStoreRecords(t, s)
	if len(r) != 1 || r[0].ChangeType != protocol.DataStoreChangeTypeChange || r[0].Change.UpdateCount != 1 ||
		r[0].Change.NewValue.ControlType != protocol.DataStoreControlDouble || r[0].Change.NewValue.DoubleValue != 3 {
		t.Fatalf("first write: %+v", r)
	}
	_ = s.SetDDUIValues(map[string]any{"a.b.n": "x"})
	r = dataStoreRecords(t, s)
	if len(r) != 1 || r[0].ChangeType != protocol.DataStoreChangeTypeUpdate || r[0].Update.UpdateCount != 2 {
		t.Fatalf("second write: %+v", r)
	}

	var got []any
	s.HandleDDUIValues(func(name string, v any, _ Controllable, _ *world.Tx) { got = append(got, name, v) },
		func(name string) bool { return name == "a.b.n" })
	h := ServerBoundDataStoreHandler{}
	_ = h.Handle(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: "a.b.n",
		Value: protocol.DataStoreValue{ControlType: protocol.DataStoreControlBoolean, BoolValue: true}, UpdateCount: 9}}, s, nil, nil)
	_ = h.Handle(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: "a.b.other", UpdateCount: 1}}, s, nil, nil)
	if len(got) != 2 || got[0] != "a.b.n" || got[1] != true {
		t.Fatalf("client writes seen: %v", got)
	}
	_ = s.SetDDUIValues(map[string]any{"a.b.n": false})
	if r = dataStoreRecords(t, s); r[0].Update.UpdateCount != 10 {
		t.Fatalf("server write after client count 9 has count %d", r[0].Update.UpdateCount)
	}
	if err := s.SetDDUIValues(map[string]any{"a.b.bad": []int{1}}); err == nil {
		t.Fatal("slice value accepted")
	}
	s.RemoveDDUIValues("a.b.n")
	_ = s.SetDDUIValues(map[string]any{"a.b.n": 1})
	if r = dataStoreRecords(t, s); r[len(r)-1].ChangeType != protocol.DataStoreChangeTypeChange {
		t.Fatalf("removed variable not defined again: %+v", r)
	}
}

// The proof screen testdata/ddui_proof (a Season 2 style sell screen): it is valid JSON whose bindings
// all read from variables the server sets, and a full show / live update / click / close round works.
func TestDDUIProofSellScreen(t *testing.T) {
	b, err := os.ReadFile("testdata/ddui_proof/ddui/root/sell.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("proof screen: %v", err)
	}

	s := newTestSession()
	values := map[string]any{
		"crossfly.sell.title":           "Sell",
		"crossfly.sell.worth":           "§fOres §6§l$1,240",
		"crossfly.sell.backpack":        "§7Backpack 212/256",
		"crossfly.sell.materials_label": "Sell materials too",
		"crossfly.sell.materials":       false,
		"crossfly.sell.sell_label":      "Sell ores  §6$1,240",
		"crossfly.sell.sell_disabled":   false,
		"crossfly.sell.sell":            0,
	}
	if err := s.SetDDUIValues(values); err != nil {
		t.Fatal(err)
	}
	if n := len(dataStoreRecords(t, s)); n != len(values) {
		t.Fatalf("%d records, want %d", n, len(values))
	}
	var closed string
	id := s.ShowDDUIScreen("crossfly:sell", nil, func(_ uint32, reason string, _ Controllable, _ *world.Tx) { closed = reason })
	show := only[*packet.ClientBoundDataDrivenUIShowScreen](t, s)
	if show.ScreenID != "crossfly:sell" || show.FormID != id {
		t.Fatalf("show: %+v", show)
	}

	// The player flips the switch and presses Sell (the button counts presses); the server sells and
	// updates the open screen in place.
	var events []string
	s.HandleDDUIValues(func(name string, v any, _ Controllable, _ *world.Tx) {
		events = append(events, name)
		if name == "crossfly.sell.sell" {
			_ = s.SetDDUIValues(map[string]any{
				"crossfly.sell.worth": "§7empty", "crossfly.sell.sell_label": "Sell ores", "crossfly.sell.sell_disabled": true,
			})
		}
	}, nil)
	h := ServerBoundDataStoreHandler{}
	_ = h.Handle(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: "crossfly.sell.materials",
		Value: protocol.DataStoreValue{ControlType: protocol.DataStoreControlBoolean, BoolValue: true}, UpdateCount: 2}}, s, nil, nil)
	_ = h.Handle(&packet.ServerBoundDataStore{Update: protocol.DataStoreUpdate{VariableName: "crossfly.sell.sell",
		Value: protocol.DataStoreValue{ControlType: protocol.DataStoreControlDouble, DoubleValue: 1}, UpdateCount: 2}}, s, nil, nil)
	if len(events) != 2 {
		t.Fatalf("events %v", events)
	}
	r := dataStoreRecords(t, s)
	if len(r) != 3 {
		t.Fatalf("live update: %d records, want 3", len(r))
	}
	for _, e := range r {
		if e.ChangeType != protocol.DataStoreChangeTypeUpdate || e.Update.UpdateCount != 2 {
			t.Fatalf("live update record %+v", e)
		}
	}

	s.CloseDDUIScreen(id)
	if c := only[*packet.ClientBoundDataDrivenUICloseScreen](t, s); c.FormID != protocol.Option(id) {
		t.Fatalf("close: %+v", c)
	}
	_ = ServerBoundDataDrivenScreenClosedHandler{}.Handle(&packet.ServerBoundDataDrivenScreenClosed{FormID: id,
		CloseReason: packet.DataDrivenScreenCloseReasonProgrammaticClose}, s, nil, nil)
	if closed != packet.DataDrivenScreenCloseReasonProgrammaticClose {
		t.Fatalf("closed reason %q", closed)
	}
}
