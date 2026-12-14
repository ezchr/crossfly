package javasession

import "testing"

func TestPlayerScaleSentOnChange(t *testing.T) {
	var ps playerScales
	if _, ok := ps.scaleToSend(5, 1); ok {
		t.Fatal("scale 1 sent for a new entity")
	}
	if s, ok := ps.scaleToSend(5, 2.5); !ok || s != 2.5 {
		t.Fatalf("got %v %v, want 2.5", s, ok)
	}
	if _, ok := ps.scaleToSend(5, 2.5); ok {
		t.Fatal("unchanged scale sent again")
	}
	if s, ok := ps.scaleToSend(5, 1); !ok || s != 1 {
		t.Fatalf("back to 1: got %v %v", s, ok)
	}
	if s, _ := ps.scaleToSend(6, 100); s != 16 {
		t.Fatalf("clamped to %v, want 16", s)
	}
	ps.forget(6)
	if _, ok := ps.scaleToSend(6, 16); !ok {
		t.Fatal("not sent again after forget")
	}
	if attributeScale < 0 {
		t.Fatal("minecraft:scale not in the attribute registry")
	}
}
