package world

import (
	"runtime/debug"
	"sync/atomic"
	"time"
)

// RecoverPanics, when on, makes a World recover a panic in a transaction (a tick, a handler or any
// function run through Exec) instead of letting it crash the process: the panic is logged through
// the World's Log with its stack, counted (see Panics), and the transaction ends as if the function
// had returned. Off by default, so a panic stops the process as before. Meant for processes that
// run several servers, where one server's bug must not stop the others.
var RecoverPanics atomic.Bool

// worldStats holds the counters of a World's ticks and recovered panics.
type worldStats struct {
	ticks, tickNanos, tickMax, panics atomic.Int64
}

// Panics returns the number of panics the World recovered: in scheduled tasks (always) and, with
// RecoverPanics, in transactions.
func (w *World) Panics() int64 { return w.stats.panics.Load() }

// TickTimes returns the number of ticks the World ran, the time they took in all, and the longest
// one since the last call to TickTimes.
func (w *World) TickTimes() (ticks int64, total, longest time.Duration) {
	return w.stats.ticks.Load(), time.Duration(w.stats.tickNanos.Load()), time.Duration(w.stats.tickMax.Swap(0))
}

// recordTick adds one tick that took d.
func (w *World) recordTick(d time.Duration) {
	w.stats.ticks.Add(1)
	w.stats.tickNanos.Add(int64(d))
	for {
		m := w.stats.tickMax.Load()
		if int64(d) <= m || w.stats.tickMax.CompareAndSwap(m, int64(d)) {
			return
		}
	}
}

// runTx calls f with tx; with RecoverPanics on, a panic in f is recovered and logged.
func (w *World) runTx(tx *Tx, f func(tx *Tx)) {
	if !RecoverPanics.Load() {
		f(tx)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			w.stats.panics.Add(1)
			w.conf.Log.Error("transaction panicked (recovered)", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	f(tx)
}
