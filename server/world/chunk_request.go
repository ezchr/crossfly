package world

import (
	"sync"
	"sync/atomic"

	"github.com/df-mc/dragonfly/server/world/chunk"
)

// chunkRequest tracks a chunk that is being loaded or generated in the
// background. All callers waiting for the same chunk share a single request.
type chunkRequest struct {
	pos       ChunkPos
	callbacks []chunkCallback
	added     bool
	signalled bool

	// mu guards state, and callbacks while a worker may read them.
	mu    sync.Mutex
	state chunkRequestState
	// queued counts the unstarted requests of the Loader that made this one.
	queued *atomic.Int32

	done   chan struct{}
	col    *chunk.Column
	err    error
	result *Column
}

// chunkRequestState distinguishes unclaimed requests from loads and skipped requests.
type chunkRequestState uint8

const (
	chunkRequestQueued chunkRequestState = iota
	chunkRequestLoading
	chunkRequestSkipped
)

// defaultChunkLoadWorkers is the number of chunk load workers started when
// Config.ChunkLoadWorkers is not set.
const defaultChunkLoadWorkers = 1

// chunkCallback is a caller waiting for a chunk.
type chunkCallback struct {
	// wanted is set to false once the caller no longer needs the chunk.
	wanted *atomic.Bool
	// receive is called with the chunk once it has been added to the world, or with nil if it was not loaded.
	receive func(tx *Tx, col *Column)
}

// chunkWorkerPool runs chunk requests on a fixed number of background workers.
type chunkWorkerPool struct {
	w     *World
	queue chan *chunkRequest
	wg    sync.WaitGroup

	mu     sync.Mutex
	closed bool
}

func newChunkWorkerPool(w *World) *chunkWorkerPool {
	return &chunkWorkerPool{w: w, queue: make(chan *chunkRequest, 4096)}
}

// doImmediate loads the chunk on the calling goroutine if no worker started on
// it yet, or waits for the worker otherwise, adds the chunk to the world and
// returns it. Callers waiting for the chunk are called after the current
// callback, because they may already be on the stack below doImmediate.
func (r *chunkRequest) doImmediate(tx *Tx) *Column {
	if r.take(chunkRequestLoading) {
		func() {
			// Closed on a panic too, so that no later caller waits for this request forever.
			defer close(r.done)
			r.col, r.err = tx.World().loadChunk(r.pos)
		}()
	}
	<-r.done
	r.add(tx)
	tx.Defer(r.signal)
	return r.result
}

// load loads or generates the chunk and hands it back to the world to be
// added.
func (r *chunkRequest) load(w *World) {
	owned, needed := r.begin()
	if !owned {
		return
	}
	if needed {
		r.col, r.err = w.loadChunk(r.pos)
	}
	close(r.done)
	w.Do(r.signal)
}

// leave moves an unstarted request to the state passed. r.mu must be held.
func (r *chunkRequest) leave(state chunkRequestState) {
	r.state = state
	if r.queued != nil {
		r.queued.Add(-1)
	}
}

// take claims an unstarted request for an immediate load or cancellation.
func (r *chunkRequest) take(state chunkRequestState) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != chunkRequestQueued {
		return false
	}
	r.leave(state)
	return true
}

// begin claims a request for a worker. needed is false if no caller wants the
// chunk any more.
func (r *chunkRequest) begin() (owned, needed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != chunkRequestQueued {
		return false, false
	}
	for _, callback := range r.callbacks {
		if callback.wanted == nil || callback.wanted.Load() {
			r.leave(chunkRequestLoading)
			return true, true
		}
	}
	r.leave(chunkRequestSkipped)
	return true, false
}

// attach adds a caller to the request, unless the request was already skipped.
func (r *chunkRequest) attach(callback chunkCallback) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == chunkRequestSkipped {
		return false
	}
	r.callbacks = append(r.callbacks, callback)
	return true
}

// abort cancels an unstarted request because the world is closing, releasing
// any callers waiting on it.
func (r *chunkRequest) abort() {
	if r.take(chunkRequestSkipped) {
		close(r.done)
	}
}

// schedule hands r to the workers without blocking. It returns false if the
// queue is full, the loader has two batches waiting, or the world is closing.
func (p *chunkWorkerPool) schedule(r *chunkRequest, batchSize int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.w.closed.Load() {
		p.closed = true
		return false
	}
	if r.queued != nil {
		// Leave room for a full batch while the previous batch is still waiting.
		if int(r.queued.Load()) >= 2*min(batchSize, cap(p.queue)) {
			return false
		}
		r.queued.Add(1)
	}
	select {
	case p.queue <- r:
		return true
	default:
		if r.queued != nil {
			r.queued.Add(-1)
		}
		return false
	}
}

// handle continuously processes chunk requests until the world starts closing.
func (p *chunkWorkerPool) handle() {
	defer p.wg.Done()
	for {
		if p.w.closed.Load() {
			p.drainAndAbort()
			return
		}
		select {
		case r := <-p.queue:
			r.load(p.w)
		case <-p.w.closeStarted:
			p.drainAndAbort()
			return
		}
	}
}

// drainAndAbort cancels all remaining requests and stops accepting new ones.
func (p *chunkWorkerPool) drainAndAbort() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for {
		select {
		case r := <-p.queue:
			r.abort()
		default:
			return
		}
	}
}

// add adds the finished chunk to the world, at most once.
func (r *chunkRequest) add(tx *Tx) {
	if r.added {
		return
	}
	r.added = true

	w := tx.World()
	pos := r.pos

	if w.chunkRequests[pos] == r {
		// A skipped request may have been replaced by a new one.
		delete(w.chunkRequests, pos)
	}
	if w.closed.Load() {
		return
	}
	if r.err != nil || r.col == nil {
		if r.err != nil {
			w.conf.Log.Error("load chunk: "+r.err.Error(), "X", pos[0], "Z", pos[1])
		}
		return
	}
	r.result = w.addChunk(pos, r.col)
}

// signal adds the finished chunk to the world if doImmediate did not do so yet
// and calls all callers waiting for it.
func (r *chunkRequest) signal(tx *Tx) {
	if r.signalled {
		return
	}
	r.signalled = true
	r.add(tx)

	w := tx.World()
	if w.closed.Load() {
		return
	}
	// The chunk may have been unloaded since it was added, so r.result could be
	// a column that is no longer part of the world.
	col := w.chunks[r.pos]
	for _, recv := range r.callbacks {
		recv.receive(tx, col)
	}
}
