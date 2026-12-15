package cmd

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world"
)

type nopRunnable struct{}

func (nopRunnable) Run(Source, *Output, *world.Tx) {}

func TestRegistriesSeparate(t *testing.T) {
	a, b := NewRegistry(), NewRegistry()
	a.Register(New("regtest_a", "", []string{"rta"}, nopRunnable{}))
	b.Register(New("regtest_b", "", nil, nopRunnable{}))
	if _, ok := a.ByAlias("rta"); !ok {
		t.Fatal("alias missing in its own registry")
	}
	if _, ok := b.ByAlias("regtest_a"); ok {
		t.Fatal("registry b sees a command of registry a")
	}
	if _, ok := ByAlias("regtest_a"); ok {
		t.Fatal("the default registry sees a command of registry a")
	}
	if n := len(a.Commands()); n != 2 {
		t.Fatalf("registry a: %d entries, want 2 (name and alias)", n)
	}
	Register(New("regtest_d", "", nil, nopRunnable{}))
	if _, ok := DefaultRegistry().ByAlias("regtest_d"); !ok {
		t.Fatal("Register does not register in the default registry")
	}
	if _, ok := a.ByAlias("regtest_d"); ok {
		t.Fatal("registry a sees a command of the default registry")
	}
}
