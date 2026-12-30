package fleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

const maxSlots = 64

type slot struct {
	host   *host
	conn   *transport
	busy   bool
	failed error
}

type host struct {
	name      string
	slots     []*slot
	limit     int
	active    int
	blobs     map[string]struct{}
	openError error
}

type Pool struct {
	// Unavailable reports a background connection failure.
	Unavailable func(name string, err error)

	ctx        context.Context
	config     Config
	hello      worker.Hello
	s          *store.Store
	binary     func() (binary, error)
	auto       bool
	local      *limit
	spare      context.Context
	cancel     context.CancelFunc
	background sync.WaitGroup

	mu      sync.Mutex
	hosts   []*host
	changed chan struct{}
	last    *slot
}

func New(ctx context.Context, c Config, s *store.Store, t zig.Tool, id string) *Pool {
	return newPool(ctx, c, s, worker.Hello{Protocol: worker.Protocol, Version: t.Version, ToolID: id})
}

func newPool(ctx context.Context, c Config, s *store.Store, hello worker.Hello) *Pool {
	spare, cancel := context.WithCancel(ctx)
	p := &Pool{
		ctx: ctx, config: c, s: s, hello: hello,
		binary: sync.OnceValues(loadBinary), changed: make(chan struct{}),
		Unavailable: func(string, error) {},
		auto:        cmp.Or(c.Route, defaultRoute) == "auto",
		local:       &limit{free: c.Slots()}, spare: spare, cancel: cancel,
	}
	for _, name := range c.Workers {
		h := &host{name: name, limit: 1, blobs: make(map[string]struct{})}
		h.slots = []*slot{{host: h}}
		p.hosts = append(p.hosts, h)
	}
	return p
}

// Close follows the last Do and waits for background work to return its
// streams. At most one stream per worker stays open between builds.
func (p *Pool) Close() {
	p.cancel()
	p.background.Wait()
	var wg sync.WaitGroup
	for _, h := range p.hosts {
		wg.Go(func() {
			parked := false
			for _, s := range h.slots {
				if s.conn == nil || s.failed != nil {
					continue
				}
				if !parked && s.conn.park(h.name, p.config.Via, p.config.Idle) {
					parked = true
				} else {
					s.conn.close()
				}
			}
		})
	}
	wg.Wait()
}

func (p *Pool) notify() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Pool) connect(ctx context.Context, s *slot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.conn != nil {
		return nil
	}
	p.mu.Lock()
	openError := s.host.openError
	p.mu.Unlock()
	if openError != nil {
		return openError
	}
	bin, err := p.binary()
	if err == nil {
		s.conn, err = p.config.connect(ctx, s.host.name, bin, p.hello)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		s.host.openError = err
	} else if err == nil && s == s.host.slots[0] {
		limit := p.config.WorkerSlots
		if limit == 0 {
			// Leave room for transfers while the worker limits compiles.
			cpus := s.conn.conn.CPUs()
			limit = max(1, 2*min(maxSlots/2, max(0, cpus)))
		}
		s.host.limit = limit
		p.notify()
	}
	return err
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

// reserve chooses a stream under the pool mutex. Automatic routing and
// retries can take only streams that have finished connecting.
func (p *Pool) reserve(inputs []store.File, skip *host, readyOnly bool) *slot {
	var best *host
	var reuse *slot
	var bytes int64
	for _, h := range p.hosts {
		if h == skip || (best != nil && h.active > best.active) {
			continue
		}
		var free *slot
		for _, s := range h.slots {
			if !s.busy && s.failed == nil && (!readyOnly || s.conn != nil) {
				free = s
				break
			}
		}
		if free == nil && (readyOnly || h.openError != nil || len(h.slots) >= h.limit) {
			continue
		}
		score := localBytes(h, inputs)
		if best == nil || h.active < best.active || score > bytes ||
			(score == bytes && free != nil && free.conn != nil && (reuse == nil || reuse.conn == nil)) {
			best, reuse, bytes = h, free, score
		}
	}
	if best == nil {
		return nil
	}
	if reuse == nil {
		reuse = &slot{host: best}
		best.slots = append(best.slots, reuse)
	}
	reuse.busy = true
	best.active++
	return reuse
}

// take returns a reserved stream or ErrLocal with ownership of a local slot.
func (p *Pool) take(inputs []store.File) (*slot, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.hosts) == 0 {
		return nil, errors.New("no workers configured")
	}
	var local chan struct{}
	if p.auto {
		local = p.local.request(false)
	}
	withdraw := func() {
		if local != nil {
			p.local.withdraw(local)
		}
	}
	var opening bool
	for {
		if err := p.ctx.Err(); err != nil {
			withdraw()
			return nil, err
		}
		select {
		case <-local:
			return nil, ErrLocal
		default:
		}
		p.mu.Lock()
		if s := p.reserve(inputs, nil, p.auto); s != nil {
			p.mu.Unlock()
			withdraw()
			return s, nil
		}
		if p.auto {
			if !opening {
				if s := p.reserve(inputs, nil, false); s != nil {
					opening = true
					p.background.Go(func() {
						err := p.connect(p.spare, s)
						if err != nil && p.spare.Err() == nil {
							p.Unavailable(s.host.name, err)
						}
						p.release(s, err, nil, nil)
					})
				}
			}
		} else if !slices.ContainsFunc(p.hosts, func(h *host) bool { return h.active != 0 }) {
			last := p.last
			p.mu.Unlock()
			return last, last.failed
		}
		changed := p.changed
		p.mu.Unlock()
		select {
		case <-p.ctx.Done():
			withdraw()
			return nil, p.ctx.Err()
		case <-local:
			return nil, ErrLocal
		case <-changed:
		}
	}
}

func (p *Pool) release(s *slot, failed error, inputs, outputs []store.File) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.busy = false
	s.host.active--
	if failed != nil {
		s.failed = failed
		p.last = s
	}
	if len(s.host.blobs)+len(outputs) > store.MaxFiles {
		clear(s.host.blobs)
	}
	for _, files := range [][]store.File{outputs, inputs} {
		for _, f := range files {
			if len(s.host.blobs) >= store.MaxFiles {
				break
			}
			s.host.blobs[f.Hash] = struct{}{}
		}
	}
	p.notify()
}

// Check probes one connection per worker before a build and reports results in
// configuration order regardless of boot latency.
func (p *Pool) Check() []error {
	result := make([]error, len(p.hosts))
	var wg sync.WaitGroup
	for i, h := range p.hosts {
		s := h.slots[0]
		if s.failed != nil {
			result[i] = s.failed
			continue
		}
		s.busy = true
		h.active++
		wg.Go(func() {
			result[i] = p.connect(p.ctx, s)
			p.release(s, result[i], nil, nil)
		})
	}
	wg.Wait()
	return result
}

func uniqueInputs(inputs []store.File) []store.File {
	unique := make([]store.File, 0, len(inputs))
	seen := make(map[string]bool, len(inputs))
	for _, f := range inputs {
		if !seen[f.Hash] {
			seen[f.Hash] = true
			unique = append(unique, f)
		}
	}
	return unique
}

// runRemote may retry on an already-open idle stream on a different
// worker. It never queues or opens a new stream for the retry.
func (p *Pool) runRemote(ctx context.Context, s *slot, inputs []store.File, submit func(*worker.Conn) (worker.Outcome, error)) (Done, error) {
	out, err := p.submit(ctx, s, inputs, submit)
	if err != nil && !errors.Is(err, worker.ErrAction) && ctx.Err() == nil {
		p.mu.Lock()
		next := p.reserve(inputs, s.host, true)
		p.mu.Unlock()
		if next != nil {
			s = next
			out, err = p.submit(ctx, s, inputs, submit)
		}
	}
	return Done{Outcome: out, Worker: s.host.name}, err
}

func (p *Pool) submit(ctx context.Context, s *slot, inputs []store.File, submit func(*worker.Conn) (worker.Outcome, error)) (worker.Outcome, error) {
	var zero worker.Outcome
	var failed error
	var verified, outputs []store.File
	defer func() { p.release(s, failed, verified, outputs) }()
	if err := p.connect(ctx, s); err != nil {
		if s.conn == nil && ctx.Err() == nil {
			failed = err
		}
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	timer := time.AfterFunc(20*time.Minute, s.conn.cancel)
	stop := context.AfterFunc(ctx, s.conn.cancel)
	out, err := submit(s.conn.conn)
	if !timer.Stop() && (err == nil || errors.Is(err, worker.ErrAction)) {
		err = context.DeadlineExceeded
	}
	if !stop() && (err == nil || errors.Is(err, worker.ErrAction)) {
		err = context.Cause(ctx)
	}
	if errors.Is(err, worker.ErrAction) {
		return zero, err
	}
	if err != nil {
		s.conn.cancel()
		s.conn.close()
		failed = fmt.Errorf("connection retired: %w", s.conn.detail(err))
		return zero, failed
	}
	if !out.Cached {
		verified = inputs
	}
	outputs = out.Result.Files
	return out, nil
}
