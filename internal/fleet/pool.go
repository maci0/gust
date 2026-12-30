package fleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

// A slot has at most one active compiler. Connections are lazy, so a warm
// build does not require a running Sortie host or network connectivity.
type slot struct {
	name   string
	conn   *transport
	failed error
}

type Pool struct {
	// Unavailable reports a worker that could not be opened in the
	// background, where no action is waiting for that worker's error.
	Unavailable func(name string, err error)

	ctx        context.Context
	spare      context.Context // for work the build can finish without
	cancel     context.CancelFunc
	background sync.WaitGroup
	auto       bool
	local      *limit
	cold       chan *slot // workers the automatic route has not opened yet
	config     Config
	hello      worker.Hello
	s          *store.Store
	binary     func() (binary, error)
	all        []*slot
	available  chan *slot
	remaining  atomic.Int64
	exhausted  chan struct{}
	last       *slot // published by closing exhausted
}

func New(ctx context.Context, c Config, s *store.Store, t zig.Tool, id string) *Pool {
	spare, cancel := context.WithCancel(ctx)
	p := &Pool{
		Unavailable: func(string, error) {},
		ctx:         ctx, spare: spare, cancel: cancel, config: c, s: s,
		auto:      cmp.Or(c.Route, defaultRoute) == "auto",
		local:     &limit{free: c.Slots()},
		cold:      make(chan *slot, len(c.Workers)),
		hello:     worker.Hello{Protocol: worker.Protocol, Version: t.Version, ToolID: id},
		binary:    sync.OnceValues(loadBinary),
		available: make(chan *slot, len(c.Workers)),
		exhausted: make(chan struct{}),
	}
	p.remaining.Store(int64(len(c.Workers)))
	for _, name := range c.Workers {
		w := &slot{name: name}
		p.all = append(p.all, w)
		if p.auto {
			p.cold <- w
		} else {
			p.available <- w
		}
	}
	return p
}

// Close must follow the last Do. It abandons connections and actions that are
// still open, so a finished build never waits for a worker it did not need.
func (p *Pool) Close() {
	p.cancel()
	p.background.Wait()
	var wg sync.WaitGroup
	for _, w := range p.all {
		if w.conn != nil {
			wg.Go(func() {
				if w.failed != nil || !w.conn.park(w.name, p.config.Via, p.config.Idle) {
					w.conn.close()
				}
			})
		}
	}
	wg.Wait()
}

func (p *Pool) connect(ctx context.Context, w *slot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.failed != nil {
		return w.failed
	}
	if w.conn != nil {
		return nil
	}
	bin, err := p.binary()
	if err == nil {
		w.conn, err = p.config.connect(ctx, w.name, bin, p.hello)
	}
	if err != nil {
		w.failed = err
	}
	return err
}

// Retire a broken connection for the rest of this build. Only the owner of
// a slot releases it. When the last one fails, wake every pending compiler
// so the coordinator can retry locally instead of waiting for a free slot.
func (p *Pool) release(w *slot) {
	if w.failed == nil {
		p.available <- w
	} else if p.remaining.Add(-1) == 0 {
		p.last = w
		close(p.exhausted)
	}
}

// Check returns results in configuration order regardless of boot latency.
func (p *Pool) Check() []error {
	result := make([]error, len(p.all))
	var wg sync.WaitGroup
	for i, w := range p.all {
		wg.Go(func() { result[i] = p.connect(p.ctx, w) })
	}
	wg.Wait()
	return result
}

// submit runs one action on a worker the caller took, then frees the worker.
func (p *Pool) submit(w *slot, plan zig.Plan) (worker.Outcome, error) {
	var zero worker.Outcome
	defer p.release(w)
	if err := p.connect(p.ctx, w); err != nil {
		return zero, err
	}
	timer := time.AfterFunc(20*time.Minute, w.conn.cancel)
	stop := context.AfterFunc(p.spare, w.conn.cancel)
	out, err := w.conn.conn.Submit(p.s, plan)
	timer.Stop()
	if !stop() && (err == nil || errors.Is(err, worker.ErrAction)) {
		err = context.Cause(p.spare)
	}
	if errors.Is(err, worker.ErrAction) {
		return zero, err
	}
	if err != nil {
		w.conn.cancel()
		w.conn.close()
		w.failed = fmt.Errorf("connection retired: %w", w.conn.detail(err))
		return zero, w.failed
	}
	return out, nil
}
