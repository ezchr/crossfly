package world

import (
	"testing"
	"time"
)

// A panic in a transaction is recovered with RecoverPanics on: the World keeps running and counts it.
func TestRecoverPanics(t *testing.T) {
	RecoverPanics.Store(true)
	defer RecoverPanics.Store(false)
	w := Config{Synchronous: true}.New()
	defer func() { _ = w.Close() }()
	select {
	case <-w.exec(func(tx *Tx) { panic("test panic") }):
	case <-time.After(5 * time.Second):
		t.Fatal("a panicking transaction never completed")
	}
	ran := false
	select {
	case <-w.exec(func(tx *Tx) { ran = true }):
	case <-time.After(5 * time.Second):
		t.Fatal("the World stopped running transactions after a panic")
	}
	if !ran {
		t.Fatal("the transaction after the panic did not run")
	}
	if n := w.Panics(); n != 1 {
		t.Fatalf("Panics() = %d, want 1", n)
	}
	w.AdvanceTick()
	if n, _, _ := w.TickTimes(); n < 1 {
		t.Fatalf("TickTimes: %d ticks after AdvanceTick, want at least 1", n)
	}
}
