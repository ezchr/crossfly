package world

import (
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

func TestPositionHistory(t *testing.T) {
	var h positionHistory
	cur := mgl64.Vec3{0, 0, 100}
	if got := h.at(5, 10, cur); got != cur {
		t.Fatalf("empty history: %v", got)
	}
	for i := int64(0); i < 40; i++ { // more than the ring holds
		h.record(i*50, mgl64.Vec3{0, 0, float64(i)})
	}
	now := int64(39*50 + 25)
	cases := []struct {
		t    int64
		want float64
	}{
		{now, 100},                       // now: current
		{39 * 50, 39},                    // exactly a sample
		{38*50 + 10, 38.2},               // between samples
		{39*50 + 12, 68.28},              // between the newest sample and now (12/25 of 39 -> 100)
		{-1000, 40 - positionHistoryLen}, // older than the ring: the oldest kept
	}
	for _, c := range cases {
		if got := h.at(c.t, now, cur)[2]; got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("at(%d) = %v, want %v", c.t, got, c.want)
		}
	}
	if h.n != positionHistoryLen {
		t.Fatalf("n = %d", h.n)
	}
}
