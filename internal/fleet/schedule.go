package fleet

import (
	"container/list"
	"context"
	"errors"
	"math/rand/v2"
	"slices"

	"gust/internal/store"
)

// The scheduler never looks at the whole fleet. A machine has no state until
// a job needs it. Machines in use are indexed by their number of jobs, and
// waiting jobs stand in one queue. Placing a job therefore costs the same
// with four machines and with millions.

// sample is how many equally loaded machines are compared for the inputs
// they already hold.
const sample = 16

// index groups machines by load. Each machine is in at most one index and
// knows its position, so it can be moved without a search.
type index struct{ byLoad [][]*host }

func (x *index) add(h *host) {
	for len(x.byLoad) <= h.active {
		x.byLoad = append(x.byLoad, nil)
	}
	h.in, h.at = x, len(x.byLoad[h.active])
	x.byLoad[h.active] = append(x.byLoad[h.active], h)
}

// remove must run before h.active changes.
func (h *host) remove() {
	if h.in == nil {
		return
	}
	group := h.in.byLoad[h.active]
	last := group[len(group)-1]
	group[h.at], last.at = last, h.at
	group[len(group)-1] = nil
	h.in.byLoad[h.active] = group[:len(group)-1]
	h.in = nil
}

// best returns a machine with the lowest load, and among several the one
// that holds most of the inputs, then the one configured first.
func (x *index) best(inputs []store.File, skip *host) *host {
	for _, group := range x.byLoad {
		var best *host
		var most int64
		start := 0
		if len(group) > sample {
			start = rand.IntN(len(group))
		}
		for i := range min(sample, len(group)) {
			h := group[(start+i)%len(group)]
			if h == skip {
				continue
			}
			if known := localBytes(h, inputs); best == nil || known > most || (known == most && h.order < best.order) {
				best, most = h, known
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

func localBytes(h *host, inputs []store.File) int64 {
	if len(h.blobs) == 0 {
		return 0
	}
	var total int64
	for _, f := range inputs {
		if _, ok := h.blobs[f.Hash]; ok {
			total += f.Size
		}
	}
	return total
}

// idle returns a stream without a job, preferably a connected one.
func (h *host) idle() *slot {
	var found *slot
	for _, s := range h.slots {
		if !s.busy && s.failed == nil {
			if s.conn != nil {
				return s
			}
			found = s
		}
	}
	return found
}

// file puts a machine where the next search has to find it, or nowhere if it
// cannot take another job.
func (p *Pool) file(h *host) {
	h.remove()
	switch s := h.idle(); {
	case s != nil && s.conn != nil:
		p.ready.add(h)
	case h.openError == nil && (s != nil || len(h.slots) < h.limit):
		p.openable.add(h)
	}
}

// host adds the next machine that has not been used so far.
func (p *Pool) host() *host {
	h := &host{name: p.config.Workers[len(p.hosts)], order: len(p.hosts), limit: 1, blobs: make(map[string]struct{})}
	p.hosts = append(p.hosts, h)
	return h
}

// reserve chooses a stream under the pool mutex: a connected one on an idle
// machine, then an unused machine, then the machine with the lowest load.
// Automatic routing and retries take only streams that are connected.
func (p *Pool) reserve(inputs []store.File, skip *host, readyOnly bool) *slot {
	h := p.ready.best(inputs, skip)
	if !readyOnly && (h == nil || h.active > 0) {
		if len(p.hosts) < len(p.config.Workers) {
			h = p.host()
		} else if other := p.openable.best(inputs, skip); other != nil && (h == nil || other.active < h.active) {
			h = other
		}
	}
	if h == nil {
		return nil
	}
	return p.reserveSlot(h, h.idle())
}

func (p *Pool) reserveSlot(h *host, s *slot) *slot {
	if s == nil {
		s = &slot{host: h}
		h.slots = append(h.slots, s)
	}
	h.remove()
	s.busy = true
	if s.link != nil {
		s.link.active.Add(1)
	}
	h.active++
	p.active++
	p.file(h)
	return s
}

// waiter is one job without a machine. It leaves both queues when it is
// served, and wants stays set until it has caused one connection to open.
type waiter struct {
	inputs []store.File
	got    chan *slot // receives nil once every worker has failed
	queued *list.Element
	wants  *list.Element
}

func (p *Pool) leave(w *waiter) {
	if w.queued != nil {
		p.waiting.Remove(w.queued)
		w.queued = nil
	}
	if w.wants != nil {
		p.wanting.Remove(w.wants)
		w.wants = nil
	}
}

// dispatch serves waiting jobs in order. Everything that frees a stream or
// allows another one ends here, with the pool mutex held.
func (p *Pool) dispatch() {
	for p.waiting.Len() > 0 {
		w := p.waiting.Front().Value.(*waiter)
		s := p.reserve(w.inputs, nil, p.auto)
		if s == nil && (p.auto || p.active > 0) {
			break
		}
		p.leave(w)
		w.got <- s
	}
	// The automatic route opens connections in the background, at most one
	// for each waiting job, so that no job has to wait for a connection.
	for p.wanting.Len() > 0 {
		w := p.wanting.Front().Value.(*waiter)
		s := p.reserve(w.inputs, nil, false)
		if s == nil {
			break
		}
		p.wanting.Remove(w.wants)
		w.wants = nil
		p.background.Go(func() {
			err := p.connect(p.spare, s)
			if err == nil && p.prepare != nil {
				stop := context.AfterFunc(p.spare, s.conn.cancel)
				if err = p.prepare(s.conn.conn); err != nil {
					err = p.retire(s, err)
				}
				stop()
			}
			if err != nil && p.spare.Err() == nil {
				p.Unavailable(s.host.name, err)
				// In a large fleet some machine is always down. Try another
				// one if the job still waits.
				p.mu.Lock()
				if w.queued != nil && w.wants == nil {
					w.wants = p.wanting.PushBack(w)
				}
				p.mu.Unlock()
			}
			p.release(s, err, nil, nil)
		})
	}
}

// take returns a reserved stream, or ErrLocal with ownership of a local slot.
// Any other error comes with the worker that failed last, if there is one.
func (p *Pool) take(inputs []store.File) (*slot, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.config.Workers) == 0 {
		return nil, errors.New("no workers configured")
	}
	var local chan struct{}
	if p.auto {
		local = p.local.request(false)
		select {
		case <-local:
			return nil, ErrLocal
		default:
		}
	}
	w := &waiter{inputs: inputs, got: make(chan *slot, 1)}
	p.mu.Lock()
	w.queued = p.waiting.PushBack(w)
	if p.auto {
		w.wants = p.wanting.PushBack(w)
	}
	p.dispatch()
	p.mu.Unlock()

	var s *slot
	var err error
	select {
	case s = <-w.got:
		if local != nil {
			p.local.withdraw(local)
		}
		if s != nil {
			return s, nil
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.last == nil {
			return nil, errors.New("no worker is available")
		}
		return p.last, p.last.failed
	case <-local:
		err = ErrLocal
	case <-p.ctx.Done():
		if local != nil {
			p.local.withdraw(local)
		}
		err = p.ctx.Err()
	}
	// A stream may have arrived at the same moment. Pass it on.
	p.mu.Lock()
	p.leave(w)
	p.mu.Unlock()
	select {
	case s = <-w.got:
		if s != nil {
			p.release(s, nil, nil, nil)
		}
	default:
	}
	return nil, err
}

// release returns a stream, or retires it if it failed, and remembers which
// files its machine now holds.
func (p *Pool) release(s *slot, failed error, inputs, outputs []store.File) {
	link := s.link
	lost := failed != nil && link != nil && link.connectionError() != nil
	var closed error
	if lost {
		closed = p.rustLinks.worker(s.host.name).closedError()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	h := s.host
	h.remove()
	s.busy = false
	h.active--
	p.active--
	if link != nil {
		link.active.Add(-1)
		if s.conn == nil {
			s.link = nil
		}
	}
	if failed != nil {
		s.failed = failed
		p.last = s
		if closed != nil {
			h.openError = closed
		}
		if p.rustLinks != nil {
			h.slots = slices.DeleteFunc(h.slots, func(other *slot) bool {
				return other == s || lost && !other.busy && other.link == link
			})
		}
	}
	if len(h.blobs)+len(outputs) > store.MaxFiles {
		clear(h.blobs)
	}
	for _, files := range [][]store.File{outputs, inputs} {
		for _, f := range files {
			if len(h.blobs) >= store.MaxFiles {
				break
			}
			h.blobs[f.Hash] = struct{}{}
		}
	}
	p.file(h)
	p.dispatch()
}
