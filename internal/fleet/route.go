package fleet

import (
	"bufio"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

const (
	defaultRoute = "remote"
	maxLocalJobs = 1024
	// A Zig compiler rarely needs more than this. The limit keeps a client
	// with many CPUs and little free memory from swapping.
	compilerMemory = 1 << 30
)

// ErrLocal says that a local slot was available before any worker.
var ErrLocal = errors.New("compile on the client")

// Slots is the number of compilers the client runs beside its workers. One per
// CPU matches Zig's own limit, so a build is never narrower than without Gust.
func (c Config) Slots() int {
	if c.LocalJobs > 0 {
		return c.LocalJobs
	}
	n := runtime.GOMAXPROCS(0)
	if free := freeMemory(); free >= 0 {
		n = min(n, int(free/compilerMemory))
	}
	return max(1, n)
}

// freeMemory returns -1 where the kernel does not report it.
func freeMemory() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return -1
	}
	defer f.Close()
	for lines := bufio.NewScanner(f); lines.Scan(); {
		if value, ok := strings.CutPrefix(lines.Text(), "MemAvailable:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(value, "kB")), 10, 64)
			if err != nil {
				return -1
			}
			return kb << 10
		}
	}
	return -1
}

// limit hands out local slots. An idle request is served only while no other
// request waits, so duplicated work never delays an action's first attempt.
type limit struct {
	mu          sync.Mutex
	free        int
	first, idle []chan struct{}
}

// request returns a channel that is closed once the caller owns a slot.
func (l *limit) request(idle bool) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ready := make(chan struct{})
	switch {
	case l.free > 0:
		l.free--
		close(ready)
	case idle:
		l.idle = append(l.idle, ready)
	default:
		l.first = append(l.first, ready)
	}
	return ready
}

func (l *limit) release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, queue := range []*[]chan struct{}{&l.first, &l.idle} {
		if len(*queue) > 0 {
			close((*queue)[0])
			*queue = (*queue)[1:]
			return
		}
	}
	l.free++
}

// withdraw ends a request, whether or not it already received its slot.
func (l *limit) withdraw(ready chan struct{}) {
	l.mu.Lock()
	for _, queue := range []*[]chan struct{}{&l.first, &l.idle} {
		if i := slices.Index(*queue, ready); i >= 0 {
			*queue = slices.Delete(*queue, i, i+1)
			l.mu.Unlock()
			return
		}
	}
	l.mu.Unlock()
	l.release()
}

// take chooses where the next action runs. The automatic route prefers a free
// local slot. Once those are busy it opens one more worker in the background
// and takes whatever is free first, so no action ever waits for a connection.
// ErrLocal means the caller owns a local slot. Any other error names the last
// worker that failed.
func (p *Pool) take() (*slot, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.all) == 0 {
		return nil, errors.New("no workers configured")
	}
	exhausted := p.exhausted
	var local chan struct{}
	if p.auto {
		local = p.local.request(false)
		select {
		case <-local:
			return nil, ErrLocal
		default:
		}
		p.open()
		exhausted = nil // The local slots can finish the build alone.
	}
	select {
	case <-local:
		return nil, ErrLocal
	case w := <-p.available:
		if local != nil {
			p.local.withdraw(local)
		}
		return w, nil
	case <-exhausted:
		return p.last, p.last.failed
	case <-p.ctx.Done():
		if local != nil {
			p.local.withdraw(local)
		}
		return nil, p.ctx.Err()
	}
}

func (p *Pool) open() {
	select {
	case w := <-p.cold:
		p.background.Go(func() {
			if err := p.connect(p.spare, w); err != nil && p.spare.Err() == nil {
				p.Unavailable(w.name, err)
			}
			p.release(w)
		})
	default:
	}
}

// Done is one finished action. Worker is empty if the client compiled it.
// Overtook names a worker that was still busy with the same action.
type Done struct {
	worker.Outcome
	Worker, Overtook string
}

// Do runs one action where it can start first. When the client has nothing
// left to start, it also compiles an action a worker still holds and uses the
// result that arrives first. A slow worker therefore costs no time. Do calls
// retry when a worker fails, before the action continues on the client.
func (p *Pool) Do(plan zig.Plan, local func(context.Context) (store.Result, error), retry func(worker string, err error)) (Done, error) {
	w, err := p.take()
	if errors.Is(err, ErrLocal) {
		return p.compile(p.ctx, local)
	}
	if p.ctx.Err() != nil {
		return Done{}, p.ctx.Err()
	}
	if err != nil {
		if w != nil {
			retry(w.name, err)
		}
		return p.Local(local)
	}

	type reply struct {
		Done
		err error
	}
	remote := make(chan reply, 1)
	p.background.Go(func() {
		out, err := p.submit(w, plan)
		remote <- reply{Done{Outcome: out, Worker: w.name}, err}
	})
	var idle chan struct{}
	if p.auto {
		idle = p.local.request(true)
	}
	select {
	case r := <-remote:
		if idle != nil {
			p.local.withdraw(idle)
		}
		if r.err == nil {
			return r.Done, nil
		}
		if p.ctx.Err() != nil {
			return Done{}, p.ctx.Err()
		}
		retry(w.name, r.err)
		return p.Local(local)
	case <-idle:
	}

	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	here := make(chan reply, 1)
	go func() {
		d, err := p.compile(ctx, local)
		here <- reply{d, err}
	}()
	select {
	case r := <-remote:
		if r.err == nil {
			cancel()
			<-here // Its compiler must not write beside the restored output.
			return r.Done, nil
		}
		if p.ctx.Err() == nil {
			retry(w.name, r.err)
		}
		l := <-here
		return l.Done, l.err
	case l := <-here:
		l.Overtook = w.name
		return l.Done, l.err
	}
}

// Local waits for a local slot and compiles there.
func (p *Pool) Local(local func(context.Context) (store.Result, error)) (Done, error) {
	ready := p.local.request(false)
	select {
	case <-ready:
		return p.compile(p.ctx, local)
	case <-p.ctx.Done():
		p.local.withdraw(ready)
		return Done{}, p.ctx.Err()
	}
}

// compile uses and then frees the local slot its caller owns.
func (p *Pool) compile(ctx context.Context, local func(context.Context) (store.Result, error)) (Done, error) {
	defer p.local.release()
	result, err := local(ctx)
	return Done{Outcome: worker.Outcome{Result: result}}, err
}
