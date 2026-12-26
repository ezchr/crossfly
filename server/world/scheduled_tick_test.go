package world

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl64"
)

// TestWorldSaveScheduledUpdates verifies that saving and closing chunks stores their scheduled updates in the order in
// which they were scheduled.
func TestWorldSaveScheduledUpdates(t *testing.T) {
	provider := columnProvider{columns: make(map[ChunkPos]*chunk.Column)}
	w := Config{Synchronous: true, Provider: provider, Blocks: scheduledTickTestRegistry()}.New()
	<-w.exec(func(tx *Tx) {
		for i := range 9 {
			pos := cube.Pos{(i % 3) * 16, 64, i}
			tx.SetBlock(pos, scheduledTickTestBlock{}, nil)
			tx.ScheduleBlockUpdate(pos, scheduledTickTestBlock{}, time.Duration(9-i)*time.Second/20)
		}
		tx.chunk(ChunkPos{3, 0}) // Not modified, so it should not be saved.
	})
	w.Save()
	saved := maps.Clone(provider.columns)
	clear(provider.columns)
	_ = w.Close()

	if len(saved) != 3 || len(provider.columns) != 3 {
		t.Fatalf("Save stored %d chunks and Close stored %d, want 3", len(saved), len(provider.columns))
	}
	for pos, want := range map[ChunkPos][]int64{{0, 0}: {9, 6, 3}, {1, 0}: {8, 5, 2}, {2, 0}: {7, 4, 1}} {
		if got := savedTicks(saved[pos]); !slices.Equal(got, want) {
			t.Errorf("Save stored updates %v for chunk %v, want %v", got, pos, want)
		}
		if got := savedTicks(provider.columns[pos]); !slices.Equal(got, want) {
			t.Errorf("Close stored updates %v for chunk %v, want %v", got, pos, want)
		}
	}
}

// TestWorldCloseEntitySchedulesUpdate verifies that updates scheduled by an entity being closed are stored with chunks
// that are yet to be closed, under the usual rules for duplicates, and that chunks with viewers are not closed.
func TestWorldCloseEntitySchedulesUpdate(t *testing.T) {
	provider := columnProvider{columns: make(map[ChunkPos]*chunk.Column)}
	w := Config{Synchronous: true, Provider: provider, Blocks: scheduledTickTestRegistry()}.New()
	defer w.Close()

	<-w.exec(func(tx *Tx) {
		for x := range 2 {
			tx.ScheduleBlockUpdate(cube.Pos{x * 16, 64}, scheduledTickTestBlock{}, time.Second/4)
			other := cube.Pos{(1 - x) * 16, 64}
			tx.AddEntity(EntitySpawnOpts{Position: mgl64.Vec3{float64(x * 16), 64}}.New(&closeFuncType{f: func() {
				tx.ScheduleBlockUpdate(other, scheduledTickTestBlock{}, time.Second/10)
				tx.ScheduleBlockUpdate(other, scheduledTickTestBlock{}, time.Second/2)
			}}, testEntityConfig{}))
		}
		tx.chunk(ChunkPos{2, 0}).viewers = []Viewer{NopViewer{}}
		w.closeUnusedChunks(tx)
	})
	if _, ok := w.chunks[ChunkPos{2, 0}]; !ok || len(w.chunks) != 1 {
		t.Errorf("%d chunks left after closing unused chunks, want only the chunk with a viewer", len(w.chunks))
	}
	if len(provider.columns) != 2 {
		t.Fatalf("%d chunks stored, want 2", len(provider.columns))
	}
	got := [][]int64{savedTicks(provider.columns[ChunkPos{0, 0}]), savedTicks(provider.columns[ChunkPos{1, 0}])}
	slices.SortFunc(got, slices.Compare)
	want := [][]int64{{5}, {5, 10}}
	if javaRedstone {
		// Nothing is scheduled while a tick of the block waits.
		want = [][]int64{{5}, {5}}
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("updates stored for the chunks = %v, want %v", got, want)
	}
}

// savedTicks returns the ticks left until every scheduled update stored in a column.
func savedTicks(col *chunk.Column) (ticks []int64) {
	for _, update := range col.ScheduledBlocks {
		ticks = append(ticks, update.Tick-col.Tick)
	}
	return ticks
}

// TestScheduledTickQueueOrder verifies the order in which due updates run: that in which they were scheduled, or by
// target tick first with Java redstone. Updates retargeted while already due still run.
func TestScheduledTickQueueOrder(t *testing.T) {
	registry := tickFuncTestRegistry()
	w := Config{Synchronous: true, Blocks: registry}.New()
	defer w.Close()

	queue := newScheduledTickQueue(0)
	var executed []int
	tickFuncTestRun = func(pos cube.Pos) {
		if executed = append(executed, pos[0]); len(executed) == 1 {
			queue.schedule(registry, pos, tickFuncTestBlock{}, time.Second/20)
			queue.retarget(registry, cube.Pos{2, 64}, tickFuncTestBlock{state: 1}, tickFuncTestBlock{})
		}
	}
	t.Cleanup(func() { tickFuncTestRun = nil })

	first, second := []int{0, 1, 2}, []int{0, 1, 2, 3, 0}
	if javaRedstone {
		first, second = []int{1, 2, 0}, []int{1, 2, 0, 3, 1}
	}
	<-w.exec(func(tx *Tx) {
		for x, delay := range []time.Duration{3, 1, 2, 4} {
			b := tickFuncTestBlock{}
			tx.SetBlock(cube.Pos{x, 64}, b, nil)
			if x == 2 {
				b.state = 1
			}
			queue.schedule(registry, cube.Pos{x, 64}, b, delay*time.Second/20)
		}
		queue.tick(tx, 3)
		if !slices.Equal(executed, first) {
			t.Errorf("updates executed at tick 3 = %v, want %v", executed, first)
		}
		queue.tick(tx, 4)
		if !slices.Equal(executed, second) {
			t.Errorf("updates executed at tick 4 = %v, want %v", executed, second)
		}
	})
}

// TestScheduledTickQueueSharedOrder verifies that updates of one tick that share their saved order, as those of chunks
// saved at different times may, run in the order they were loaded, whatever else is in the queue.
func TestScheduledTickQueueSharedOrder(t *testing.T) {
	registry := tickFuncTestRegistry()
	w := Config{Synchronous: true, Blocks: registry}.New()
	defer w.Close()

	var executed []int
	tickFuncTestRun = func(pos cube.Pos) { executed = append(executed, pos[0]) }
	t.Cleanup(func() { tickFuncTestRun = nil })

	<-w.exec(func(tx *Tx) {
		queue := newScheduledTickQueue(0)
		b := tickFuncTestBlock{}
		var want []int
		for x := range 40 {
			pos := cube.Pos{x, 64}
			tx.SetBlock(pos, b, nil)
			tick := int64(5)
			if x%3 == 0 {
				tick = int64(1 + x%4)
			} else {
				want = append(want, x)
			}
			queue.add([]scheduledTick{{pos: pos, b: b, bhash: registry.BlockHash(b), t: tick, order: 7}})
		}
		for tick := range int64(4) {
			queue.tick(tx, tick+1)
		}
		executed = nil
		queue.tick(tx, 5)
		if !slices.Equal(executed, want) {
			t.Errorf("updates executed at tick 5 = %v, want %v", executed, want)
		}
	})
}

// TestScheduledTickQueueAddDuplicate verifies that a loaded update is not added if the same block at the same position
// was scheduled while its chunk was not loaded, and that other updates are.
func TestScheduledTickQueueAddDuplicate(t *testing.T) {
	registry := tickFuncTestRegistry()
	registry.Finalize()
	b, pos := tickFuncTestBlock{}, cube.Pos{8, 64, 8}
	loaded := func(pos cube.Pos, tick int64) scheduledTick {
		return scheduledTick{pos: pos, b: b, bhash: registry.BlockHash(b), t: tick}
	}
	later := 2
	if javaRedstone {
		// Nothing is added while a tick of the block waits, whenever it is due.
		later = 1
	}
	for _, test := range []struct {
		name string
		add  scheduledTick
		want int
	}{
		{name: "same tick", add: loaded(pos, 110), want: 1},
		{name: "earlier tick", add: loaded(pos, 105), want: 1},
		{name: "later tick", add: loaded(pos, 115), want: later},
		{name: "other position", add: loaded(pos.Side(cube.FaceUp), 110), want: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			queue := newScheduledTickQueue(100)
			queue.schedule(registry, pos, b, time.Second/2)
			queue.add([]scheduledTick{test.add})
			if got := len(queue.ticks); got != test.want {
				t.Fatalf("queue holds %d scheduled ticks, want %d", got, test.want)
			}
		})
	}
}

// TestScheduledTickQueueRemoveChunkKeepsOrder verifies that updates left after removing a chunk, on its own or detached
// with others, all run at their exact tick, including those retargeted in the meantime.
func TestScheduledTickQueueRemoveChunkKeepsOrder(t *testing.T) {
	registry := tickFuncTestRegistry()
	var executed []int
	tickFuncTestRun = func(pos cube.Pos) { executed = append(executed, pos[2]) }
	t.Cleanup(func() { tickFuncTestRun = nil })

	for _, detach := range []bool{false, true} {
		w := Config{Synchronous: true, Blocks: registry}.New()
		<-w.exec(func(tx *Tx) {
			queue := newScheduledTickQueue(0)
			for i := range 64 {
				// Every tick has one update, with those at even ticks in the chunk removed.
				tick := 1 + i*37%64
				pos := cube.Pos{(1 - tick%2) * 16, 64 + tick/16, tick % 16}
				tx.SetBlock(pos, tickFuncTestBlock{}, nil)
				queue.schedule(registry, pos, tickFuncTestBlock{state: 1}, time.Duration(tick)*time.Second/20)
			}
			if detach {
				queue.detachChunks([]ChunkPos{{0, 0}, {1, 0}})
			}
			for index := range maps.Clone(queue.furthestTicks) {
				queue.retarget(registry, index.pos, tickFuncTestBlock{state: 1}, tickFuncTestBlock{})
			}
			queue.removeChunk(ChunkPos{1, 0})
			queue.attachChunks()

			for tick := 1; tick <= 64; tick++ {
				executed = nil
				queue.tick(tx, int64(tick))
				if want := []int{tick % 16}[:tick%2]; !slices.Equal(executed, want) {
					t.Errorf("detach=%t: updates executed at tick %d = %v, want %v", detach, tick, executed, want)
				}
			}
			if len(queue.ticks) != 0 || len(queue.furthestTicks) != 0 || len(queue.detached) != 0 || len(queue.pending) != 0 {
				t.Errorf("detach=%t: queue not empty after all ticks: %v", detach, queue)
			}
		})
		_ = w.Close()
	}
}

// TestEntityHandlesWithin verifies that handles are yielded across chunks without opening their entities, and that
// entities removed while iterating are skipped.
func TestEntityHandlesWithin(t *testing.T) {
	w := Config{Synchronous: true}.New()
	defer w.Close()

	state := &blockingOpenState{firstOpen: make(chan struct{}), secondOpen: make(chan struct{}), release: make(chan struct{})}
	close(state.release)

	<-w.exec(func(tx *Tx) {
		// Load every chunk the box spans: with fewer loaded, chunks are visited in no particular order.
		tx.chunk(ChunkPos{0, -1})
		tx.chunk(ChunkPos{1, -1})

		var want []*EntityHandle
		for _, x := range []float64{15.4, 15.5, 16.5, 20} {
			h := EntitySpawnOpts{Position: mgl64.Vec3{x, 4, 0}}.New(blockingOpenType{}, blockingOpenConfig{state: state})
			tx.AddEntity(h)
			want = append(want, h)
		}
		handles, opens := tx.EntityHandlesWithin(cube.Box(15, 0, -1, 17, 5, 1)), state.opens.Load()
		if got := slices.Collect(handles); !slices.Equal(got, want[:3]) {
			t.Errorf("handles within box = %v, want %v", got, want[:3])
		}
		if got := state.opens.Load(); got != opens {
			t.Errorf("EntityHandlesWithin opened %d entities, want 0", got-opens)
		}

		var got []*EntityHandle
		for h := range handles {
			if got = append(got, h); h == want[0] {
				e, _ := want[1].Entity(tx)
				tx.RemoveEntity(e)
			}
		}
		if want := []*EntityHandle{want[0], want[2]}; !slices.Equal(got, want) {
			t.Errorf("handles after removing an entity while iterating = %v, want %v", got, want)
		}
	})
}

// columnProvider is a Provider that records the columns stored.
type columnProvider struct {
	NopProvider
	columns map[ChunkPos]*chunk.Column
}

func (p columnProvider) StoreColumn(pos ChunkPos, _ Dimension, col *chunk.Column) error {
	p.columns[pos] = col
	return nil
}

// tickFuncTestRun is called for every scheduled tick of a tickFuncTestBlock. Tests using it must stay serial.
var tickFuncTestRun func(cube.Pos)

// tickFuncTestBlock is a block with two states that calls tickFuncTestRun for every scheduled tick.
type tickFuncTestBlock struct{ state int }

func (b tickFuncTestBlock) EncodeBlock() (string, map[string]any) {
	return "test:tick_func", map[string]any{"state": int32(b.state)}
}
func (b tickFuncTestBlock) Hash() (uint64, uint64)                        { return 1 << 50, uint64(b.state) }
func (tickFuncTestBlock) Model() BlockModel                               { return nil }
func (tickFuncTestBlock) ScheduledTick(pos cube.Pos, _ *Tx, _ *rand.Rand) { tickFuncTestRun(pos) }

// tickFuncTestRegistry returns a BlockRegistry with both states of a tickFuncTestBlock.
func tickFuncTestRegistry() BlockRegistry {
	registry := NewBlockRegistry()
	for state := range 2 {
		b := tickFuncTestBlock{state: state}
		name, properties := b.EncodeBlock()
		registry.RegisterBlockState(BlockState{Name: name, Properties: properties})
		registry.RegisterBlock(b)
	}
	return registry
}

// closeFuncType is an entity type with entities that call f when closed.
type closeFuncType struct {
	testEntityType
	f func()
}

func (c *closeFuncType) Open(_ *Tx, handle *EntityHandle, data *EntityData) Entity {
	return &closeFuncEntity{testEntity: testEntity{handle: handle, data: data}, f: c.f}
}

type closeFuncEntity struct {
	testEntity
	f func()
}

func (e *closeFuncEntity) Close() error {
	e.f()
	return nil
}
