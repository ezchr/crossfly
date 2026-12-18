//go:build crossfly_full

package commands

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world"
)

// /difficulty takes Bedrock's names, first letters and 0-3; the World Settings screen sends it.
func TestParseDifficulty(t *testing.T) {
	for arg, want := range map[difficultyName]world.Difficulty{
		"peaceful": world.DifficultyPeaceful, "E": world.DifficultyEasy, "normal": world.DifficultyNormal,
		"h": world.DifficultyHard, "0": world.DifficultyPeaceful, "1": world.DifficultyEasy,
		"2": world.DifficultyNormal, "3": world.DifficultyHard,
	} {
		if d, ok := parseDifficulty(arg); !ok || d != want {
			t.Errorf("%q: got %v, %v; want %v", arg, d, ok, want)
		}
	}
	for _, arg := range []difficultyName{"4", "-1", "extreme", ""} {
		if _, ok := parseDifficulty(arg); ok {
			t.Errorf("%q accepted", arg)
		}
	}
}
