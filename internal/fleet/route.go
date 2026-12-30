package fleet

import (
	"bufio"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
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

// Slots is the number of compilers the client runs beside its workers. Each
// Zig compiler uses several threads, so one per CPU would overload it.
func (c Config) Slots() int {
	if c.LocalJobs > 0 {
		return c.LocalJobs
	}
	n := runtime.GOMAXPROCS(0) / 4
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

// take chooses where the next action runs. The automatic route prefers a free
// local slot. Once those are busy it opens one more worker in the background
// and takes whatever is free first, so no action ever waits for a connection.
func (p *Pool) take() (*slot, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	exhausted := p.exhausted
	var local chan struct{}
	if p.auto {
		select {
		case p.local <- struct{}{}:
			return nil, ErrLocal
		default:
		}
		p.open()
		// Without workers the local slots still finish the build.
		local, exhausted = p.local, nil
	}
	select {
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	case <-exhausted:
		return nil, p.last.failed
	case local <- struct{}{}:
		return nil, ErrLocal
	case w := <-p.available:
		return w, nil
	}
}

func (p *Pool) open() {
	select {
	case w := <-p.cold:
		p.opening.Go(func() {
			if err := p.connect(p.spare, w); err != nil && p.spare.Err() == nil {
				p.Unavailable(w.name, err)
			}
			p.release(w)
		})
	default:
	}
}

// AcquireLocal waits for a local slot after a worker failed.
func (p *Pool) AcquireLocal() error {
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	case p.local <- struct{}{}:
		return nil
	}
}

func (p *Pool) ReleaseLocal() { <-p.local }
