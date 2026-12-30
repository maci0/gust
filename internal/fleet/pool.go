package fleet

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"fmt"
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
	order     int // position in the configuration
	slots     []*slot
	limit     int
	active    int
	blobs     map[string]struct{}
	openError error
	in        *index // where the scheduler finds this machine, and its place there
	at        int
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
	gateway    gateway

	mu       sync.Mutex
	hosts    []*host // machines used so far, in configured order
	ready    index   // machines with a connected stream to spare
	openable index   // machines that can open another stream
	waiting  list.List
	wanting  list.List
	active   int
	last     *slot
}

func New(ctx context.Context, c Config, s *store.Store, t zig.Tool, id string) *Pool {
	return newPool(ctx, c, s, worker.Hello{Protocol: worker.Protocol, Version: t.Version, ToolID: id})
}

func newPool(ctx context.Context, c Config, s *store.Store, hello worker.Hello) *Pool {
	spare, cancel := context.WithCancel(ctx)
	p := &Pool{
		ctx: ctx, config: c, s: s, hello: hello,
		binary:      sync.OnceValues(loadBinary),
		Unavailable: func(string, error) {},
		auto:        cmp.Or(c.Route, defaultRoute) == "auto",
		local:       &limit{free: c.Slots()}, spare: spare, cancel: cancel,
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
	p.gateway.close(p.config)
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
		r, failed := p.relay()
		switch {
		case failed != nil:
			err = failed
		case r != nil:
			s.conn, err = p.config.through(ctx, r, s.host.name, bin, p.hello)
		default:
			s.conn, err = p.config.connect(ctx, s.host.name, bin, p.hello)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		s.host.openError = err
		p.file(s.host)
	} else if err == nil && s == s.host.slots[0] {
		limit := p.config.WorkerSlots
		if limit == 0 {
			// Leave room for transfers while the worker limits compiles.
			cpus := s.conn.conn.CPUs()
			limit = max(1, 2*min(maxSlots/2, max(0, cpus)))
		}
		s.host.limit = limit
		p.file(s.host)
		p.dispatch()
	}
	return err
}

// Check probes one connection per worker before a build and reports results in
// configuration order regardless of boot latency.
func (p *Pool) Check() []error {
	result := make([]error, len(p.config.Workers))
	var wg sync.WaitGroup
	for i := range p.config.Workers {
		p.mu.Lock()
		if i == len(p.hosts) {
			h := p.host()
			h.slots = []*slot{{host: h}}
		}
		h := p.hosts[i]
		s := h.slots[0]
		if s.failed != nil {
			result[i] = s.failed
			p.mu.Unlock()
			continue
		}
		h.remove()
		s.busy = true
		h.active++
		p.active++
		p.file(h)
		p.mu.Unlock()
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
