package fleet

import (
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
	ctx       context.Context
	config    Config
	hello     worker.Hello
	s         *store.Store
	binary    func() (binary, error)
	all       []*slot
	available chan *slot
	remaining atomic.Int64
	exhausted chan struct{}
	last      *slot // published by closing exhausted
}

func New(ctx context.Context, c Config, s *store.Store, t zig.Tool, id string) *Pool {
	p := &Pool{
		ctx: ctx, config: c, s: s,
		hello:     worker.Hello{Protocol: worker.Protocol, Version: t.Version, ToolID: id},
		binary:    sync.OnceValues(loadBinary),
		available: make(chan *slot, len(c.Workers)),
		exhausted: make(chan struct{}),
	}
	p.remaining.Store(int64(len(c.Workers)))
	for _, name := range c.Workers {
		w := &slot{name: name}
		p.all = append(p.all, w)
		p.available <- w
	}
	return p
}

func (p *Pool) Close() {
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

func (p *Pool) connect(w *slot) error {
	if err := p.ctx.Err(); err != nil {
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
		w.conn, err = p.config.connect(p.ctx, w.name, bin, p.hello)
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
		wg.Go(func() { result[i] = p.connect(w) })
	}
	wg.Wait()
	return result
}

func (p *Pool) Compile(plan zig.Plan) (worker.Outcome, string, error) {
	var zero worker.Outcome
	if len(p.all) == 0 {
		return zero, "", errors.New("no workers configured")
	}
	var w *slot
	select {
	case <-p.ctx.Done():
		return zero, "", p.ctx.Err()
	case <-p.exhausted:
		return zero, p.last.name, p.last.failed
	case w = <-p.available:
	}
	defer p.release(w)
	if err := p.connect(w); err != nil {
		return zero, w.name, err
	}
	timer := time.AfterFunc(20*time.Minute, w.conn.cancel)
	stop := context.AfterFunc(p.ctx, w.conn.cancel)
	out, err := w.conn.conn.Submit(p.s, plan)
	timer.Stop()
	if !stop() && (err == nil || errors.Is(err, worker.ErrAction)) {
		err = context.Cause(p.ctx)
	}
	if errors.Is(err, worker.ErrAction) {
		return zero, w.name, err
	}
	if err != nil {
		w.conn.cancel()
		w.conn.close()
		w.failed = fmt.Errorf("connection retired: %w", w.conn.detail(err))
		return zero, w.name, w.failed
	}
	return out, w.name, nil
}
