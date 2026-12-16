package world

import (
	"time"

	"github.com/go-gl/mathgl/mgl64"
)

// positionHistoryLen is how many positions an entity's history holds: one a tick, so 24 cover
// 1.2 s at 20 TPS, more than any rewind for lag compensation needs.
const positionHistoryLen = 24

// positionSample is where an entity was at a moment (Unix nanoseconds).
type positionSample struct {
	at  int64
	pos mgl64.Vec3
}

// positionHistory is a ring of an entity's recent positions, oldest overwritten first. It is
// only touched inside the world's transactions, so it needs no lock.
type positionHistory struct {
	s    [positionHistoryLen]positionSample
	n    int // samples held
	next int // where the next sample goes
}

// record adds a sample. A sample no newer than the last one replaces it.
func (h *positionHistory) record(at int64, pos mgl64.Vec3) {
	if h.n > 0 {
		last := &h.s[(h.next+positionHistoryLen-1)%positionHistoryLen]
		if at <= last.at {
			last.at, last.pos = max(at, last.at), pos
			return
		}
	}
	h.s[h.next] = positionSample{at: at, pos: pos}
	h.next = (h.next + 1) % positionHistoryLen
	h.n = min(h.n+1, positionHistoryLen)
}

// at returns the position at time t, interpolated between the samples around it. current is
// the position now (at time now), which counts as the newest sample. Before the oldest sample,
// the oldest is returned.
func (h *positionHistory) at(t, now int64, current mgl64.Vec3) mgl64.Vec3 {
	if t >= now || h.n == 0 {
		return current
	}
	newer := positionSample{at: now, pos: current}
	for i := 1; i <= h.n; i++ {
		s := h.s[(h.next+positionHistoryLen-i)%positionHistoryLen]
		if s.at >= newer.at {
			continue
		}
		if t >= s.at {
			f := float64(t-s.at) / float64(newer.at-s.at)
			return s.pos.Add(newer.pos.Sub(s.pos).Mul(f))
		}
		newer = s
	}
	return newer.pos
}

// RecordPosition notes that the entity was at pos at time at. The world records the position of
// every living entity each tick; this is for tests and for code that wants a sample in between.
// It must be called inside a transaction of the entity's world.
func (e *EntityHandle) RecordPosition(at time.Time, pos mgl64.Vec3) {
	if e.posHist == nil {
		e.posHist = new(positionHistory)
	}
	e.posHist.record(at.UnixNano(), pos)
}

// PositionAt returns where the entity was at time t, interpolated between the positions recorded
// each tick, with its current position standing for time now. Without a history, or for a t at
// or after now, it is the current position; before the oldest recorded position (about a second
// back), the oldest. It must be called inside a transaction of the entity's world.
func (e *EntityHandle) PositionAt(t, now time.Time) mgl64.Vec3 {
	if e.posHist == nil {
		return e.data.Pos
	}
	return e.posHist.at(t.UnixNano(), now.UnixNano(), e.data.Pos)
}

// recordsPosition reports whether the world keeps a position history for e: living entities,
// which are what players fight.
func recordsPosition(e Entity) bool {
	_, ok := e.(interface{ Health() float64 })
	return ok
}
