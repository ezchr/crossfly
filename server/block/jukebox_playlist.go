package block

import (
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
)

// Jukebox playlists (Bedrock 1.26.70): a single chest or trapped chest directly above a jukebox is its
// playlist (blocks with the minecraft:jukebox_playlist_source component). Its discs play in slot order;
// empty slots and other items are skipped and the list loops. When a disc ends the next one swaps in (the
// finished disc goes into the slot the next one came from), when the chest holds no disc the finished
// disc plays again, and taking the disc out of the jukebox moves on to the next disc. The jukebox
// remembers the slot it played last (PlaylistPosition in its NBT, as in BDS).

// playlistSource returns the inventory of the playlist container above the jukebox at pos.
func playlistSource(tx *world.Tx, pos cube.Pos) (*playlistChest, bool) {
	c, ok := tx.Block(pos.Side(cube.FaceUp)).(Chest)
	if !ok || c.Paired() {
		return nil, false
	}
	return &playlistChest{c: c, pos: pos.Side(cube.FaceUp)}, true
}

// playlistChest is the chest of a jukebox playlist.
type playlistChest struct {
	c   Chest
	pos cube.Pos
}

// nextDisc returns the first slot after from (looping) that holds a music disc.
func (s *playlistChest) nextDisc(tx *world.Tx, from int) (slot int, st item.Stack, ok bool) {
	inv := s.c.Inventory(tx, s.pos)
	n := inv.Size()
	if n == 0 {
		return 0, item.Stack{}, false
	}
	for i := 1; i <= n; i++ {
		slot = ((from+i)%n + n) % n
		it, _ := inv.Item(slot)
		if _, disc := it.Item().(item.MusicDisc); disc && !it.Empty() {
			return slot, it, true
		}
	}
	return 0, item.Stack{}, false
}

// playlistNext plays the next disc of the playlist above the jukebox at pos once the current disc is
// over. It reports whether the playlist handled the end of the song.
func (j Jukebox) playlistNext(pos cube.Pos, tx *world.Tx) bool {
	src, ok := playlistSource(tx, pos)
	if !ok {
		return false
	}
	from := -1
	if j.fromPlaylist {
		from = j.PlaylistPosition
	}
	slot, next, ok := src.nextDisc(tx, from)
	if !ok {
		// No disc in the chest: the finished disc repeats.
		if d, has := j.Disc(); has {
			j.startDisc(pos, tx, j.Item, d)
			return true
		}
		return false
	}
	inv := src.c.Inventory(tx, src.pos)
	one, rest := next.Grow(1-next.Count()), next.Grow(-1)
	if !j.Item.Empty() && rest.Empty() {
		// The finished disc swaps into the slot of the next one.
		_ = inv.SetItem(slot, j.Item)
	} else {
		_ = inv.SetItem(slot, rest)
		if !j.Item.Empty() {
			if _, err := inv.AddItem(j.Item); err != nil {
				dropItem(tx, j.Item, pos.Side(cube.FaceUp).Vec3Middle())
			}
		}
	}
	j.PlaylistPosition, j.fromPlaylist = slot, true
	j.startDisc(pos, tx, one, one.Item().(item.MusicDisc).DiscType)
	return true
}

// watchPlaylist makes an idle jukebox at pos check its playlist chest once a second, so that discs put
// into the chest start playing by themselves.
func watchPlaylist(pos cube.Pos, tx *world.Tx) {
	if j, ok := tx.Block(pos).(Jukebox); ok {
		if _, has := playlistSource(tx, pos); has {
			tx.ScheduleBlockUpdate(pos, j, time.Second)
		}
	}
}

// playlistIdle runs for a jukebox that plays nothing: if the chest above holds a disc it starts playing,
// otherwise the jukebox looks again in a second for as long as the chest is there.
func (j Jukebox) playlistIdle(pos cube.Pos, tx *world.Tx) {
	src, ok := playlistSource(tx, pos)
	if !ok {
		return
	}
	if _, _, has := src.nextDisc(tx, -1); has && j.playlistNext(pos, tx) {
		return
	}
	tx.ScheduleBlockUpdate(pos, j, time.Second)
}
