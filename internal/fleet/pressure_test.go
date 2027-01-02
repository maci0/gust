package fleet

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"testing"
	"time"

	"gust/internal/worker"
)

// The only stand-in is an already connected stream. Exercise the real
// automatic local-first path, ready index, FIFO and release path. No dial,
// compiler process, goroutine per worker or production store is required.
func measurePressure(t *testing.T, n int, compact bool) {
	t.Helper()
	const client = 32
	c := Config{LocalJobs: client}
	if compact {
		c.Workers = []string{fmt.Sprintf("[gust-1..gust-%d]", n)}
	} else {
		c.Workers = fleetOf(n)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	budget := int(c.BuildCapacity(math.MaxUint32))
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	p := newPool(ctx, c, nil, worker.Hello{})
	defer p.cancel()
	if !p.auto || p.workerCount() != n || budget <= client {
		t.Fatal("incorrect capacity or routing")
	}
	// Back the connected host records with contiguous slices so the fixture
	// measures allocation of work rather than a million transport handshakes.
	hosts := make([]host, n)
	streams := make([]slot, n)
	refs := make([]*slot, n)
	p.hosts = make([]*host, n)
	ready := &transport{}
	for i := range n {
		h := &hosts[i]
		streams[i] = slot{host: h, conn: ready}
		refs[i] = &streams[i]
		*h = host{order: i, name: p.workerName(i), limit: 1, slots: refs[i : i+1 : i+1]}
		p.hosts[i] = h
		p.file(h)
	}
	for range client {
		if s, err := p.take(nil); s != nil || !errors.Is(err, ErrLocal) {
			t.Fatal("automatic route bypassed available client")
		}
	}
	used := make([]bool, n)
	exposed := min(budget-client, n)
	for i := range n {
		s, err := p.take(nil)
		if err != nil || s == nil || !s.busy || s.host.active != 1 {
			t.Fatalf("assignment %d: %v", i, err)
		}
		id := s.host.order
		if used[id] || p.active != i+1 {
			t.Fatalf("duplicate or lost assignment %d", i)
		}
		used[id] = true
		if i+1 == exposed && len(p.ready.byLoad[0]) != n-exposed {
			t.Fatal("incorrect spare capacity at the driver budget")
		}
		if i+1 == min(n, 50) && len(p.ready.byLoad[0]) != n-min(n, 50) {
			t.Fatal("sparse demand overassigned")
		}
	}
	if len(p.ready.byLoad[0]) != 0 || p.active != n {
		t.Fatal("idle worker despite enough ready work")
	}
	// One additional job must wait until a worker slot is available.
	type result struct {
		s   *slot
		err error
	}
	next := make(chan result, 1)
	go func() { s, err := p.take(nil); next <- result{s, err} }()
	for {
		p.mu.Lock()
		queued := p.waiting.Len()
		p.mu.Unlock()
		if queued == 1 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-next:
			t.Fatal("extra job did not queue")
		default:
			runtime.Gosched()
		}
	}
	p.release(&streams[n-1], nil, nil, nil)
	got := <-next
	if got.err != nil || got.s != &streams[n-1] {
		t.Fatalf("queued job lost: %v", got.err)
	}
	for i := range n {
		p.release(&streams[i], nil, nil, nil)
	}
	for range client {
		p.local.release()
	}
	if p.active != 0 || p.local.free != client || p.waiting.Len() != 0 || p.wanting.Len() != 0 || len(p.ready.byLoad[0]) != n {
		t.Fatal("capacity leak")
	}
	t.Logf("workers=%d compact=%t jobs=%d overflow=%d unused=%d all=%d duplicates=0 queue=1", n, compact, budget, exposed, n-exposed, n)
}

func TestAutomaticPressure(t *testing.T) {
	sizes := []int{2, 4, 256, 257, 1000}
	if os.Getenv("GUST_TEST_POOL_PRESSURE") == "1" {
		sizes = append(sizes, 10000, 100000, 1000000)
	}
	for _, n := range sizes {
		for _, compact := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d/compact=%t", n, compact), func(t *testing.T) { measurePressure(t, n, compact) })
		}
	}
}
