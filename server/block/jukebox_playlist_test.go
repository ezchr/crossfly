package block

import (
	"context"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/sound"
)

// A chest on a jukebox is its playlist (Bedrock 1.26.70): discs play in slot order skipping other items,
// the finished disc swaps into the slot of the next one, the list loops, and with no disc in the chest the
// finished disc repeats.
func TestJukeboxPlaylist(t *testing.T) {
	w := world.Config{}.New()
	t.Cleanup(func() { _ = w.Close() })
	pos := cube.Pos{0, 64, 0}
	disc := func(d sound.DiscType) item.Stack { return item.NewStack(item.MusicDisc{DiscType: d}, 1) }
	playing := func(tx *world.Tx) sound.DiscType {
		d, ok := tx.Block(pos).(Jukebox).Disc()
		if !ok {
			t.Fatal("the jukebox has no disc")
		}
		return d
	}
	err := w.Do(func(tx *world.Tx) {
		tx.SetBlock(pos, Jukebox{}, nil)
		tx.SetBlock(pos.Side(cube.FaceUp), NewChest(), nil)
		inv := tx.Block(pos.Side(cube.FaceUp)).(Chest).Inventory(tx, pos.Side(cube.FaceUp))
		_ = inv.SetItem(2, disc(sound.DiscCat()))
		_ = inv.SetItem(3, item.NewStack(item.Stick{}, 1))
		_ = inv.SetItem(5, disc(sound.DiscFlurry()))

		j := tx.Block(pos).(Jukebox)
		j.startDisc(pos, tx, disc(sound.Disc13()), sound.Disc13())

		// 13 ends: cat (slot 2) swaps in, 13 goes into slot 2.
		if !tx.Block(pos).(Jukebox).playlistNext(pos, tx) || playing(tx) != sound.DiscCat() {
			t.Fatalf("after 13: playing %v, want cat", playing(tx))
		}
		if it, _ := inv.Item(2); it.Item() != (item.MusicDisc{DiscType: sound.Disc13()}) {
			t.Fatalf("slot 2 holds %v, want 13", it)
		}
		// cat ends: the stick is skipped, flurry (slot 5) swaps in.
		tx.Block(pos).(Jukebox).playlistNext(pos, tx)
		if playing(tx) != sound.DiscFlurry() {
			t.Fatalf("after cat: playing %v, want flurry", playing(tx))
		}
		// flurry ends: the list loops to slot 2 (13).
		tx.Block(pos).(Jukebox).playlistNext(pos, tx)
		if playing(tx) != sound.Disc13() {
			t.Fatalf("after flurry: playing %v, want 13", playing(tx))
		}
		if j := tx.Block(pos).(Jukebox); j.PlaylistPosition != 2 {
			t.Fatalf("PlaylistPosition %v, want 2", j.PlaylistPosition)
		}
		// No discs left in the chest: the disc repeats.
		inv.Clear()
		tx.Block(pos).(Jukebox).playlistNext(pos, tx)
		if playing(tx) != sound.Disc13() {
			t.Fatalf("empty chest: playing %v, want 13 again", playing(tx))
		}
		// The position is saved like BDS's PlaylistPosition.
		if v := tx.Block(pos).(Jukebox).EncodeNBT()["PlaylistPosition"]; v != int32(2) {
			t.Fatalf("NBT PlaylistPosition %v, want 2", v)
		}
	}).Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}
