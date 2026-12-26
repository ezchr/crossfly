package world

import (
	"cmp"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/internal/sliceutil"
)

// ticker implements World ticking methods.
type ticker struct {
	interval time.Duration
}

// tickLoop starts ticking the World 20 times every second, updating all
// entities, blocks and other features such as the time and weather of the
// world, as required.
func (t ticker) tickLoop(w *World) {
	tc := time.NewTicker(t.interval)
	defer tc.Stop()
	for {
		select {
		case <-tc.C:
			<-w.exec(t.tick)
		case <-w.closing:
			// World is being closed: Stop ticking and get rid of a task.
			w.running.Done()
			return
		}
	}
}

// AdvanceTick advances the World by a single tick. It is generally only useful
// for Worlds created with Config.Synchronous set: other Worlds tick
// automatically 20 times per second. Synchronous Worlds tick loaded chunks
// even when no viewers are present.
func (w *World) AdvanceTick() {
	<-w.exec(ticker{}.tick)
}

// tick performs a tick on the World and updates the time, weather, blocks and
// entities that require updates.
func (t ticker) tick(tx *Tx) {
	start := time.Now()
	viewers, loaders := tx.World().allViewers()
	w := tx.World()
	defer func() { w.recordTick(time.Since(start)) }()
	if javaRedstone {
		w.ticked = true
	}

	w.set.Lock()
	if s := w.set.Spawn; s[1] > tx.Range()[1] && w.Dimension() == Overworld {
		// Vanilla will set the spawn position's Y value to max to indicate that
		// the player should spawn at the highest position in the world.
		w.set.Spawn[1] = tx.highestObstructingBlock(s[0], s[2]) + 1
	}
	if len(viewers) == 0 && w.set.CurrentTick != 0 && !w.conf.Synchronous {
		// Don't continue ticking if no viewers are in the world. Synchronous
		// worlds only tick on explicit AdvanceTick calls, so they always tick.
		w.set.Unlock()
		return
	}
	if w.advance {
		w.set.CurrentTick++
		if w.set.TimeCycle {
			w.set.Time++
		}
		if w.set.WeatherCycle {
			w.advanceWeather()
		}
	}

	if fullBuild {
		w.updateWeatherIntensity()
	}
	rain, thunder, tick, tim, cycle := w.set.Raining, w.set.Thundering && w.set.Raining, w.set.CurrentTick, int(w.set.Time), w.set.TimeCycle

	tryAdvanceDay := false
	if tx.w.set.RequiredSleepTicks > 0 {
		tx.w.set.RequiredSleepTicks--
		tryAdvanceDay = tx.w.set.RequiredSleepTicks <= 0
	}

	w.set.Unlock()

	if tryAdvanceDay {
		t.tryAdvanceDay(tx, cycle)
	}

	if tick%20 == 0 {
		for _, viewer := range viewers {
			if w.Dimension().TimeCycle() && cycle {
				viewer.ViewTime(tim)
			}
			if w.Dimension().WeatherCycle() {
				viewer.ViewWeather(rain, thunder)
			}
		}
	}
	if thunder {
		w.tickLightning(tx)
	}

	if !javaRedstone {
		t.tickEntities(tx, tick)
		for _, h := range tickHooks {
			h(tx)
		}
		w.scheduledUpdates.tick(tx, tick)
		// Block events queued by components (Crossfly Full) run once a tick, after the scheduled ticks.
		w.runBlockEvents(tx, nil)
		t.tickBlocksRandomly(tx, loaders, tick)
		t.performNeighbourUpdates(tx)
		w.redstone.tick(tx, tick)
		return
	}
	// Java Edition's tick order (Crossfly Full, Java redstone).
	// Block ticks scheduled during this tick (by entities as well) count their delay from this world tick.
	w.scheduledUpdates.currentTick = tick
	clear(w.pistonDisplacement)
	w.scheduledUpdates.tick(tx, tick)
	// Java runs the neighbour updates a scheduled tick causes right away, so pistons they reach queue their
	// block events for this tick, before block entities (moving blocks) tick: a sticky piston turned off by an
	// observer then retracts while its blocks are still moving and drops them, as in flying machines.
	t.flushUpdates(tx, tick)
	w.runBlockEvents(tx, func() { t.flushUpdates(tx, tick) })
	// Java (ServerLevel.tick) ticks entities after block ticks and block events and before block entities: TNT
	// primed by a block event this tick burns its first fuse tick now, as in Java.
	t.tickEntities(tx, tick)
	for _, h := range tickHooks {
		h(tx)
	}
	t.flushUpdates(tx, tick)
	t.tickBlocksRandomly(tx, loaders, tick)
	t.performNeighbourUpdates(tx)
	w.redstone.tick(tx, tick)
	// Block events queued from here on (a piston its moved blocks updated as they landed) wait for the next tick, as
	// Java Edition runs block events once a tick, before block entities tick.
}

// performNeighbourUpdates performs all block updates that came as a result of a neighbouring block being changed.
func (t ticker) performNeighbourUpdates(tx *Tx) {
	if !javaRedstone {
		t.performNeighbourUpdateRound(tx)
		return
	}
	// Updates caused by these updates run in the same tick, as Java Edition runs a chain of neighbour updates at once
	// (a line of powered rails turns on together). The cap stops a block that keeps updating itself.
	for done := 0; len(tx.World().neighbourUpdates) > 0 && done < maxChainedNeighbourUpdates; {
		done += t.performNeighbourUpdateRound(tx)
	}
}

// maxChainedNeighbourUpdates is how many neighbour updates may run in one tick before the rest wait for the next.
const maxChainedNeighbourUpdates = 1 << 16

// performNeighbourUpdateRound runs the neighbour updates queued so far and returns how many there were.
func (t ticker) performNeighbourUpdateRound(tx *Tx) int {
	updates := slices.Clone(tx.World().neighbourUpdates)
	clear(tx.World().neighbourUpdates)
	tx.World().neighbourUpdates = tx.World().neighbourUpdates[:0]

	tx.World().neighbourUpdateDepth++
	defer func() { tx.World().neighbourUpdateDepth-- }()
	for _, update := range updates {
		pos, changedNeighbour := update.pos, update.neighbour
		if ticker, ok := tx.Block(pos).(NeighbourUpdateTicker); ok {
			ticker.NeighbourUpdateTick(pos, changedNeighbour, tx)
		}
		if liquid, ok := tx.additionalLiquid(pos); ok {
			if ticker, ok := liquid.(NeighbourUpdateTicker); ok {
				ticker.NeighbourUpdateTick(pos, changedNeighbour, tx)
			}
		}
	}
	return len(updates)
}

// tickBlocksRandomly executes random block ticks in loaded chunks within range of loaders.
func (t ticker) tickBlocksRandomly(tx *Tx, loaders []*Loader, tick int64) {
	var (
		r             = int32(tx.World().tickRange())
		g             randUint4
		blockEntities []cube.Pos
		randomBlocks  []cube.Pos
	)
	if r == 0 {
		// NOP if the simulation distance is 0.
		return
	}

	loaded := make([]ChunkPos, 0, len(loaders))
	if tx.World().conf.Synchronous {
		loaded = slices.Collect(maps.Keys(tx.World().chunks))
	} else {
		for _, loader := range loaders {
			loader.mu.RLock()
			pos := loader.pos
			loader.mu.RUnlock()

			loaded = append(loaded, pos)
		}
	}

	bt := &tx.World().beTicks
	if javaRedstone {
		bt.begin()
		defer bt.end()
	}
	for pos, c := range tx.World().chunks {
		if !t.anyWithinDistance(pos, loaded, r) {
			// No loaders in this chunk that are within the simulation distance, so proceed to the next.
			continue
		}
		if javaRedstone {
			bt.collect(pos, c)
		} else {
			blockEntities = append(blockEntities, slices.Collect(maps.Keys(c.BlockEntities))...)
		}

		cx, cz := int(pos[0]<<4), int(pos[1]<<4)

		// We generate up to j random positions for every sub chunk.
		for j := 0; j < tx.World().conf.RandomTickSpeed; j++ {
			x, y, z := g.uint4(tx.World().r), g.uint4(tx.World().r), g.uint4(tx.World().r)

			for i, sub := range c.Sub() {
				if sub.Empty() {
					// SubChunk is empty, so skip it right away.
					continue
				}
				// Generally we would want to make sure the block has its block entities, but provided blocks
				// with block entities are generally ticked already, we are safe to assume that blocks
				// implementing the RandomTicker don't rely on additional block entity data.
				if rid := sub.Layers()[0].At(x, y, z); tx.World().conf.Blocks.RandomTickBlock(rid) {
					subY := (i + (tx.Range().Min() >> 4)) << 4
					randomBlocks = append(randomBlocks, cube.Pos{cx + int(x), subY + int(y), cz + int(z)})

					// Only generate new coordinates if a tickable block was actually found. If not, we can just re-use
					// the coordinates for the next sub chunk.
					x, y, z = g.uint4(tx.World().r), g.uint4(tx.World().r), g.uint4(tx.World().r)
				}
			}
		}
	}

	for _, pos := range randomBlocks {
		if rb, ok := tx.Block(pos).(RandomTicker); ok {
			rb.RandomTick(pos, tx, tx.World().r)
		}
	}
	if !javaRedstone {
		w := tx.World()
		w.analogWatchers = w.analogWatchers[:0]
		for _, pos := range blockEntities {
			b := tx.Block(pos)
			if tb, ok := b.(TickerBlock); ok {
				tb.Tick(tick, pos, tx)
			}
			if _, ok := b.(RedstoneAnalogWatcher); ok {
				w.analogWatchers = append(w.analogWatchers, pos)
			}
		}
		// Then the comparators among them look at what they read (how full a container is changes without a block
		// update), in a fixed order.
		if len(w.analogWatchers) > 0 {
			sortRedstonePositions(w.analogWatchers)
			for _, pos := range w.analogWatchers {
				if aw, ok := tx.Block(pos).(RedstoneAnalogWatcher); ok {
					aw.RedstoneAnalogCheck(pos, tx)
				}
			}
		}
		return
	}
	// Java ticks block entities in the order they were added; map order would make machines random.
	w := tx.World()
	bt.sort(w)
	bt.entries = bt.run(bt.entries, func(pos cube.Pos) {
		if tb, ok := tx.Block(pos).(TickerBlock); ok {
			tb.Tick(tick, pos, tx)
			// Java runs a block entity's updates before the next one ticks: a moved block that arrives updates a
			// piston beside it while the rest of its line is still moving (and so cannot be pushed yet).
			t.flushUpdates(tx, tick)
		}
	})
	// Then what watches the block entities (comparators reading containers), once every block entity has ticked.
	w.analogWatchers = w.analogWatchers[:0]
	bt.run(bt.analogList(), func(pos cube.Pos) {
		if aw, ok := tx.Block(pos).(RedstoneAnalogWatcher); ok {
			w.analogWatchers = append(w.analogWatchers, pos)
			aw.RedstoneAnalogCheck(pos, tx)
		}
	})
}

// anyWithinDistance checks if any of the ChunkPos loaded are within the distance r of the ChunkPos pos.
func (t ticker) anyWithinDistance(pos ChunkPos, loaded []ChunkPos, r int32) bool {
	for _, chunkPos := range loaded {
		xDiff, zDiff := chunkPos[0]-pos[0], chunkPos[1]-pos[1]
		if (xDiff*xDiff)+(zDiff*zDiff) <= r*r {
			// The chunk was within the simulation distance of at least one viewer, so we can proceed to
			// ticking the block.
			return true
		}
	}
	return false
}

// tickEntities ticks all entities in the world, making sure they are still located in the correct chunks and
// updating where necessary.
func (t ticker) tickEntities(tx *Tx, tick int64) {
	now := time.Now().UnixNano()
	for handle, lastPos := range tx.World().entities {
		e := handle.mustEntity(tx)
		chunkPos := chunkPosFromVec3(handle.data.Pos)

		c, ok := tx.World().chunks[chunkPos]
		if !ok {
			continue
		}

		if lastPos != chunkPos {
			// The entity was stored using an outdated chunk position. We update it and make sure it is ready
			// for loaders to view it.
			tx.World().entities[handle] = chunkPos
			// Both chunks are saved again: the entity is stored with the chunk it is in.
			c.Entities, c.modified = append(c.Entities, handle), true

			var viewers []Viewer

			// When changing an entity's world, then teleporting it immediately, we could end up in a situation
			// where the old chunk of the entity was not loaded. In this case, it should be safe simply to ignore
			// the loaders from the old chunk. We can assume they never saw the entity in the first place.
			if old, ok := tx.World().chunks[lastPos]; ok {
				old.Entities, old.modified = sliceutil.DeleteVal(old.Entities, handle), true
				viewers = old.viewers
			}

			for _, viewer := range viewers {
				if slices.Index(c.viewers, viewer) == -1 {
					// First we hide the entity from all loaders that were previously viewing it, but no
					// longer are.
					viewer.HideEntity(e)
				}
			}
			for _, viewer := range c.viewers {
				if slices.Index(viewers, viewer) == -1 {
					// Then we show the entity to all loaders that are now viewing the entity in the new
					// chunk.
					showEntity(e, viewer)
				}
			}
		}

		if tx.World().conf.Synchronous || len(c.viewers) > 0 {
			if te, ok := e.(TickerEntity); ok {
				te.Tick(tx, tick)
			}
			if handle.posHist != nil || recordsPosition(e) {
				if handle.posHist == nil {
					handle.posHist = new(positionHistory)
				}
				handle.posHist.record(now, handle.data.Pos)
			}
		}
	}
}

// randUint4 is a structure used to generate random uint4s.
type randUint4 struct {
	x uint64
	n uint8
}

// uint4 returns a random uint4.
func (g *randUint4) uint4(r *rand.Rand) uint8 {
	if g.n == 0 {
		g.x = r.Uint64()
		g.n = 16
	}
	val := g.x & 0b1111

	g.x >>= 4
	g.n--
	return uint8(val)
}

// scheduledTickQueue implements a queue for scheduled block updates. Scheduled
// block updates are both position and block type specific.
type scheduledTickQueue struct {
	ticks scheduledTickHeap
	// due holds the ticks being run by tick.
	due []scheduledTick
	// detached holds the ticks taken out of the heap by detachChunks.
	detached      map[ChunkPos][]scheduledTick
	furthestTicks map[scheduledTickIndex]int64
	currentTick   int64
	nextOrder     int64
	// nextSeq is the seq of the next tick added to the queue.
	nextSeq uint64
	// pending counts the ticks not yet due per position and tick type, for Java redstone: Java keeps one scheduled
	// tick per position and block (or fluid) type (LevelChunkTicks.schedule drops a tick while one is pending).
	pending map[scheduledTickType]int
}

// scheduledTickType is a position and the tick type of a block there (scheduledTickKind).
type scheduledTickType struct {
	pos  cube.Pos
	kind uint64
}

// scheduledTickKind is the type Java keys a scheduled tick by: the block type, or for a liquid its fluid type, a
// source (Fluids.WATER) and flowing liquid (Fluids.FLOWING_WATER) being different types.
func scheduledTickKind(b Block) uint64 {
	if b == nil {
		return 0
	}
	base, _ := b.Hash()
	kind := base << 1
	if l, ok := b.(Liquid); ok && l.LiquidDepth() == 8 && !l.LiquidFalling() {
		kind |= 1
	}
	return kind
}

type scheduledTick struct {
	pos      cube.Pos
	b        Block
	bhash    uint64
	t        int64
	priority TickPriority
	order    int64
	// seq numbers ticks as they are added to the queue. Unlike order, which is saved and may be shared by ticks of
	// chunks loaded later, it is unique.
	seq uint64
	// cancelled is set for a due tick cancelled before it ran.
	cancelled bool
}

// scheduledTickHeap is a binary min-heap with the earliest scheduled tick at index 0. Unlike container/heap, it does
// not allocate for every push and pop.
type scheduledTickHeap []scheduledTick

// push adds a scheduled tick to the heap.
func (h *scheduledTickHeap) push(t scheduledTick) {
	*h = append(*h, t)
	s := *h
	for i := len(s) - 1; i > 0; {
		parent := (i - 1) / 2
		if s[parent].t <= s[i].t {
			return
		}
		s[parent], s[i] = s[i], s[parent]
		i = parent
	}
}

// pop removes the earliest scheduled tick from the heap and returns it.
func (h *scheduledTickHeap) pop() scheduledTick {
	s, last := *h, len(*h)-1
	t := s[0]
	s[0], s[last] = s[last], scheduledTick{}
	*h = s[:last]
	h.down(0)
	return t
}

// init restores the heap order after arbitrary changes.
func (h scheduledTickHeap) init() {
	for i := len(h)/2 - 1; i >= 0; i-- {
		h.down(i)
	}
}

// down moves the scheduled tick at index i down to its place in the heap.
func (h scheduledTickHeap) down(i int) {
	for {
		child := 2*i + 1
		if child >= len(h) {
			return
		}
		if right := child + 1; right < len(h) && h[right].t < h[child].t {
			child = right
		}
		if h[i].t <= h[child].t {
			return
		}
		h[i], h[child] = h[child], h[i]
		i = child
	}
}

type scheduledTickIndex struct {
	pos  cube.Pos
	hash uint64
}

// newScheduledTickQueue creates a queue for scheduled block ticks.
func newScheduledTickQueue(tick int64) *scheduledTickQueue {
	return &scheduledTickQueue{furthestTicks: make(map[scheduledTickIndex]int64), currentTick: tick, pending: make(map[scheduledTickType]int)}
}

// tick processes scheduled ticks, calling ScheduledTicker.ScheduledTick for any
// block update that is scheduled for the tick passed, and removing it from the
// queue.
func (queue *scheduledTickQueue) tick(tx *Tx, tick int64) {
	queue.currentTick = tick
	if !javaRedstone {
		queue.tickInOrder(tx, tick)
		return
	}

	// Collect before invoking callbacks: they may schedule, cancel or retarget future work. queue.due stays empty
	// meanwhile, as that does not affect the ticks already due.
	due := queue.popDue(queue.due[:0], tick)
	queue.due = nil
	for _, t := range due {
		queue.unpend(t)
	}
	queue.forgetFurthest(due, tick)
	if len(due) == 0 {
		queue.due = due
		return
	}
	// Java Edition keeps fluid ticks in a queue of their own and runs it after all block ticks of the tick
	// (ServerLevel.tick: blockTicks, then fluidTicks). Run in between, the updates of flowing water reach observers
	// and pistons before their own ticks do, a flying machine's pistons fire in another order, and a flooder ends
	// up moving its waterlogged block with a full push, which places it dry: the flooder loses its water.
	slices.SortFunc(due, func(a, b scheduledTick) int {
		if d := cmp.Compare(fluidTick(a), fluidTick(b)); d != 0 {
			return d
		}
		if d := cmp.Compare(a.t, b.t); d != 0 {
			return d
		}
		if d := cmp.Compare(a.priority, b.priority); d != 0 {
			return d
		}
		if d := cmp.Compare(a.order, b.order); d != 0 {
			return d
		}
		return cmp.Compare(a.seq, b.seq)
	})
	w := tx.World()
	// Java Edition keeps one scheduled tick per block type and position. Ticks here are kept per state, so blocks
	// schedule every state they may have by then; once one tick of a block type ran at a position, the others of
	// that type due in the same tick are dropped, as they would not exist in Java.
	type posType struct {
		pos  cube.Pos
		base uint64
	}
	ran := make(map[posType]bool)
	for _, t := range due {
		b := tx.Block(t.pos)
		var key posType
		if t.b != nil {
			base, _ := t.b.Hash()
			key = posType{pos: t.pos, base: base}
			if ran[key] {
				continue
			}
		}
		// ServerLevel.tickBlock/tickFluid: the tick runs if a block (or fluid) of its type is there, in any state.
		kind := scheduledTickKind(t.b)
		if ticker, ok := b.(ScheduledTicker); ok && scheduledTickKind(b) == kind {
			if t.b != nil {
				ran[key] = true
			}
			ticker.ScheduledTick(t.pos, tx, w.r)
		} else if liquid, ok := tx.additionalLiquid(t.pos); ok && scheduledTickKind(liquid) == kind {
			if ticker, ok := liquid.(ScheduledTicker); ok {
				ticker.ScheduledTick(t.pos, tx, w.r)
			}
		}
	}
	clear(due)
	queue.due = due[:0]
}

// popDue moves the ticks due at the tick passed from the heap to due, in no particular order.
func (queue *scheduledTickQueue) popDue(due []scheduledTick, tick int64) []scheduledTick {
	for len(queue.ticks) > 0 && queue.ticks[0].t <= tick {
		due = append(due, queue.ticks.pop())
	}
	return due
}

// forgetFurthest removes the furthest ticks that have passed, being those of the due ticks passed.
func (queue *scheduledTickQueue) forgetFurthest(due []scheduledTick, tick int64) {
	for _, t := range due {
		index := scheduledTickIndex{pos: t.pos, hash: t.bhash}
		if furthest, ok := queue.furthestTicks[index]; ok && furthest <= tick {
			delete(queue.furthestTicks, index)
		}
	}
	if len(queue.furthestTicks) > len(queue.ticks) {
		// Cancelling the ticks of a block may leave entries of its other states without a tick.
		maps.DeleteFunc(queue.furthestTicks, func(_ scheduledTickIndex, t int64) bool { return t <= tick })
	}
}

// unpend notes that the tick t is no longer waiting.
func (queue *scheduledTickQueue) unpend(t scheduledTick) {
	key := scheduledTickType{pos: t.pos, kind: scheduledTickKind(t.b)}
	if queue.pending[key] <= 1 {
		delete(queue.pending, key)
		return
	}
	queue.pending[key]--
}

// pend notes that the tick t waits.
func (queue *scheduledTickQueue) pend(t scheduledTick) {
	if queue.pending == nil {
		queue.pending = make(map[scheduledTickType]int)
	}
	queue.pending[scheduledTickType{pos: t.pos, kind: scheduledTickKind(t.b)}]++
}

// fluidTick is 1 for a tick scheduled for a liquid, which Java Edition runs after the block ticks, and 0 otherwise.
func fluidTick(t scheduledTick) int {
	if _, ok := t.b.(Liquid); ok {
		return 1
	}
	return 0
}

// tickInOrder runs the due ticks in the order they were scheduled, without Java Edition's priorities.
func (queue *scheduledTickQueue) tickInOrder(tx *Tx, tick int64) {
	queue.due = queue.popDue(queue.due, tick)
	sortScheduledTicks(queue.due)

	w := tx.World()
	for _, t := range queue.due {
		if t.cancelled {
			continue
		}
		b := tx.Block(t.pos)
		if ticker, ok := b.(ScheduledTicker); ok && w.conf.Blocks.BlockHash(b) == t.bhash {
			ticker.ScheduledTick(t.pos, tx, w.r)
		} else if liquid, ok := tx.additionalLiquid(t.pos); ok && w.conf.Blocks.BlockHash(liquid) == t.bhash {
			if ticker, ok := liquid.(ScheduledTicker); ok {
				ticker.ScheduledTick(t.pos, tx, w.r)
			}
		}
	}

	// Clear scheduled ticks that were processed from the queue.
	queue.forgetFurthest(queue.due, tick)
	clear(queue.due)
	queue.due = queue.due[:0]
}

// schedule schedules a block update at the position passed for the block type
// passed after a specific delay. A block update is only scheduled if no block
// update with the same position and block type is already scheduled at a later
// time than the newly scheduled update.
func (queue *scheduledTickQueue) schedule(br BlockRegistry, pos cube.Pos, b Block, delay time.Duration) {
	queue.schedulePriority(br, pos, b, delay, TickPriorityNormal)
}

func (queue *scheduledTickQueue) schedulePriority(br BlockRegistry, pos cube.Pos, b Block, delay time.Duration, priority TickPriority) {
	resTick := queue.currentTick + int64(max(delay/(time.Second/20), 1))
	index := scheduledTickIndex{pos: pos, hash: br.BlockHash(b)}
	if javaRedstone {
		// LevelChunkTicks.schedule: nothing is scheduled while a tick of the same type waits at the position, however
		// soon or late it is due.
		if queue.pending[scheduledTickType{pos: pos, kind: scheduledTickKind(b)}] > 0 {
			return
		}
	} else if t, ok := queue.furthestTicks[index]; ok && t >= resTick && t > queue.currentTick {
		return
	}
	queue.furthestTicks[index] = resTick
	queue.nextOrder++
	t := scheduledTick{pos: pos, t: resTick, b: b, bhash: index.hash, priority: priority, order: queue.nextOrder}
	queue.push(t)
	if javaRedstone {
		queue.pend(t)
	}
}

// push adds a scheduled tick to the queue, after all ticks added before it.
func (queue *scheduledTickQueue) push(t scheduledTick) {
	t.seq = queue.nextSeq
	queue.nextSeq++

	pos := chunkPosFromBlockPos(t.pos)
	if ticks, ok := queue.detached[pos]; ok {
		queue.detached[pos] = append(ticks, t)
		return
	}
	queue.ticks.push(t)
}

// retarget moves the ticks scheduled at pos for from over to to, for a block whose state changed
// without a block update, so that they still run.
func (queue *scheduledTickQueue) retarget(br BlockRegistry, pos cube.Pos, from, to Block) {
	old := scheduledTickIndex{pos: pos, hash: br.BlockHash(from)}
	furthest, ok := queue.furthestTicks[old]
	if !ok {
		return
	}
	index := scheduledTickIndex{pos: pos, hash: br.BlockHash(to)}
	// Loading a chunk while ticks run may retarget those still due (queue.due is empty with Java redstone).
	for _, ticks := range [...][]scheduledTick{queue.ticks, queue.due, queue.detached[chunkPosFromBlockPos(pos)]} {
		for i, t := range ticks {
			if t.pos == pos && t.bhash == old.hash {
				if javaRedstone && t.t > queue.currentTick {
					queue.unpend(t)
					queue.pend(scheduledTick{pos: pos, b: to})
				}
				ticks[i].b, ticks[i].bhash = to, index.hash
			}
		}
	}
	delete(queue.furthestTicks, old)
	queue.furthestTicks[index] = max(queue.furthestTicks[index], furthest)
}

// fromChunk returns all scheduled ticks positioned within a ChunkPos, in the order in which they were added.
func (queue *scheduledTickQueue) fromChunk(pos ChunkPos) []scheduledTick {
	if ticks, ok := queue.detached[pos]; ok {
		return ticks
	}
	var m []scheduledTick
	for _, t := range queue.ticks {
		if pos == chunkPosFromBlockPos(t.pos) {
			m = append(m, t)
		}
	}
	sortScheduledTicks(m)
	return m
}

// fromChunks returns the result of fromChunk for every ChunkPos passed, while searching the queue only once.
func (queue *scheduledTickQueue) fromChunks(positions []ChunkPos) map[ChunkPos][]scheduledTick {
	if len(queue.ticks) == 0 || len(positions) == 0 {
		return nil
	}
	if len(positions) == 1 {
		return map[ChunkPos][]scheduledTick{positions[0]: queue.fromChunk(positions[0])}
	}
	m := make(map[ChunkPos][]scheduledTick, len(positions))
	for _, pos := range positions {
		m[pos] = nil
	}
	for _, t := range queue.ticks {
		pos := chunkPosFromBlockPos(t.pos)
		if ticks, ok := m[pos]; ok {
			m[pos] = append(ticks, t)
		}
	}
	for _, ticks := range m {
		sortScheduledTicks(ticks)
	}
	return m
}

// sortScheduledTicks sorts ticks by the order in which they were added to the queue.
func sortScheduledTicks(ticks []scheduledTick) {
	slices.SortFunc(ticks, func(a, b scheduledTick) int {
		return cmp.Compare(a.seq, b.seq)
	})
}

// removeChunk removes all scheduled ticks positioned within a ChunkPos.
func (queue *scheduledTickQueue) removeChunk(pos ChunkPos) {
	remove := func(t scheduledTick) {
		if javaRedstone && t.t > queue.currentTick {
			queue.unpend(t)
		}
		delete(queue.furthestTicks, scheduledTickIndex{pos: t.pos, hash: t.bhash})
	}
	if ticks, ok := queue.detached[pos]; ok {
		for _, t := range ticks {
			remove(t)
		}
		delete(queue.detached, pos)
		return
	}
	queue.deleteFunc(func(t scheduledTick) bool {
		if chunkPosFromBlockPos(t.pos) != pos {
			return false
		}
		remove(t)
		return true
	})
}

// deleteFunc deletes all scheduled ticks from the heap for which f returns true.
func (queue *scheduledTickQueue) deleteFunc(f func(t scheduledTick) bool) {
	n := len(queue.ticks)
	if queue.ticks = slices.DeleteFunc(queue.ticks, f); len(queue.ticks) != n {
		queue.ticks.init()
	}
}

// detachChunks moves the scheduled ticks of the chunks passed out of the heap, so that removing these chunks one by
// one does not search it every time. The ticks otherwise remain part of the queue. attachChunks must be called before
// the queue is next ticked.
func (queue *scheduledTickQueue) detachChunks(positions []ChunkPos) {
	if len(positions) < 2 {
		return
	}
	queue.detached = queue.fromChunks(positions)
	if len(queue.detached) == 0 {
		return
	}
	queue.deleteFunc(func(t scheduledTick) bool {
		_, ok := queue.detached[chunkPosFromBlockPos(t.pos)]
		return ok
	})
}

// attachChunks moves scheduled ticks of detached chunks that were not removed back to the heap.
func (queue *scheduledTickQueue) attachChunks() {
	for _, ticks := range queue.detached {
		for _, t := range ticks {
			queue.ticks.push(t)
		}
	}
	queue.detached = nil
}

// add adds a slice of scheduled ticks, loaded with a chunk, to the queue. Ticks that schedule would not have added are
// skipped: a block may have been scheduled while its chunk was not loaded, and would otherwise be ticked twice.
func (queue *scheduledTickQueue) add(ticks []scheduledTick) {
	for i := range ticks {
		if ticks[i].order == 0 {
			queue.nextOrder++
			ticks[i].order = queue.nextOrder
		} else {
			queue.nextOrder = max(queue.nextOrder, ticks[i].order)
		}
	}
	if javaRedstone {
		// Only the ticks that waited before count: the ticks of one save do not replace each other, as in Java
		// (LevelChunkTicks.unpack).
		ticks = slices.DeleteFunc(ticks, func(t scheduledTick) bool {
			return queue.pending[scheduledTickType{pos: t.pos, kind: scheduledTickKind(t.b)}] > 0
		})
	}
	for _, t := range ticks {
		index := scheduledTickIndex{pos: t.pos, hash: t.bhash}
		existing, ok := queue.furthestTicks[index]
		if !javaRedstone && ok && existing >= t.t && existing > queue.currentTick {
			continue
		}
		queue.furthestTicks[index] = max(existing, t.t)
		queue.push(t)
		if javaRedstone && t.t > queue.currentTick {
			queue.pend(t)
		}
	}
}
