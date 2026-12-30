package fleet

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gust/internal/worker"
	"gust/internal/zig"
)

// autoPool is a pool on the automatic route with a fixed local limit.
func autoPool(t *testing.T, jobs int, names ...string) *Pool {
	t.Helper()
	base := fakePool(t, names...)
	c := base.config
	c.Route, c.LocalJobs = "auto", jobs
	p := New(base.ctx, c, base.s, zig.Tool{Version: base.hello.Version}, base.hello.ToolID)
	p.binary = base.binary
	t.Cleanup(p.Close)
	return p
}

func TestFreeLocalSlotOpensNoSession(t *testing.T) {
	p := autoPool(t, 1, "gust-1", "gust-2")
	for range 5 {
		if _, _, err := p.Compile(fixturePlan()); !errors.Is(err, ErrLocal) {
			t.Fatal("a free client sent work away", err)
		}
		p.ReleaseLocal()
	}
	contacts(t)
}

func TestOverflowUsesEverySlot(t *testing.T) {
	p := autoPool(t, 2, "gust-1", "gust-2", "gust-3", "gust-4")
	type place struct {
		w   *slot
		err error
	}
	got := make(chan place, 8)
	for range 8 {
		go func() { w, err := p.take(); got <- place{w, err} }()
	}
	local, workers := 0, map[*slot]bool{}
	for range 6 {
		switch g := <-got; {
		case errors.Is(g.err, ErrLocal):
			local++
		case g.err != nil || workers[g.w]:
			t.Fatal("invalid or shared worker slot", g.err)
		default:
			workers[g.w] = true
		}
	}
	if local != 2 || len(workers) != 4 {
		t.Fatalf("used %d local slots and %d workers", local, len(workers))
	}
	select {
	case <-got:
		t.Fatal("a slot ran two compilers")
	case <-time.After(20 * time.Millisecond):
	}
	// The remaining two finish as soon as any slot is free again.
	p.ReleaseLocal()
	<-got
	for w := range workers {
		p.release(w)
		break
	}
	<-got
}

func TestSlowWorkerDelaysNothing(t *testing.T) {
	p := autoPool(t, 1, "gust-slow")
	start := time.Now()
	if _, err := p.take(); !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, p.ReleaseLocal)
	if _, err := p.take(); !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
	p.Close()
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("a connection that never opened held the build for %s", d)
	}
}

func TestRandomFailuresCompleteOnce(t *testing.T) {
	const limit = 3
	p := autoPool(t, limit, "gust-ok", "gust-drop", "gust-down", "gust-2")
	var down atomic.Int32
	p.Unavailable = func(name string, err error) {
		if name != "gust-down" || err == nil {
			t.Errorf("reported %s: %v", name, err)
		}
		down.Add(1)
	}
	random := rand.New(rand.NewPCG(1, 2))
	var running, local, remote atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		work := time.Duration(random.IntN(4)) * time.Millisecond
		wg.Go(func() {
			_, _, err := p.Compile(fixturePlan())
			// The stand-in worker answers every action it completes with this.
			if errors.Is(err, worker.ErrAction) {
				remote.Add(1)
				return
			}
			if !errors.Is(err, ErrLocal) {
				if err := p.AcquireLocal(); err != nil {
					t.Error(err)
					return
				}
			}
			defer p.ReleaseLocal()
			if n := running.Add(1); n > limit {
				t.Errorf("%d compilers exceed the local limit", n)
			}
			time.Sleep(work)
			running.Add(-1)
			local.Add(1)
		})
	}
	wg.Wait()
	if local.Load()+remote.Load() != 100 || local.Load() < limit || down.Load() > 1 {
		t.Fatalf("%d local, %d remote, %d unavailable", local.Load(), remote.Load(), down.Load())
	}
}

func TestLostWorkersLeaveLocalSlots(t *testing.T) {
	p := autoPool(t, 1, "gust-down")
	lost := make(chan struct{})
	p.Unavailable = func(string, error) { close(lost) }
	if _, err := p.take(); !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
	next := make(chan error, 1)
	go func() { _, err := p.take(); next <- err }()
	<-lost
	select {
	case err := <-next:
		t.Fatal("a lost worker released a waiting action", err)
	case <-time.After(20 * time.Millisecond):
	}
	p.ReleaseLocal()
	if err := <-next; !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
}

func TestCancelStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := New(ctx, Config{Route: "auto", LocalJobs: 1}, nil, zig.Tool{}, "")
		if err := p.AcquireLocal(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		go func() { _, err := p.take(); done <- err }()
		go func() { done <- p.AcquireLocal() }()
		synctest.Wait()
		cancel()
		for range 2 {
			if err := <-done; err == nil || errors.Is(err, ErrLocal) {
				t.Error("a cancelled action received a slot")
			}
		}
	})
}

func TestRouteSettings(t *testing.T) {
	isolatedConfig(t)
	t.Setenv("GUST_ROUTE", "auto")
	t.Setenv("GUST_LOCAL_JOBS", "3")
	if c, err := Load("", ""); err != nil || c.Route != "auto" || c.Slots() != 3 {
		t.Fatalf("%+v %v", c, err)
	}
	for _, v := range []string{"0", "-1", "many", "1025"} {
		t.Setenv("GUST_LOCAL_JOBS", v)
		if _, err := Load("", ""); err == nil {
			t.Errorf("accepted GUST_LOCAL_JOBS=%s", v)
		}
	}
	t.Setenv("GUST_LOCAL_JOBS", "")
	if c, err := Load("", ""); err != nil || c.Slots() < 1 {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("GUST_ROUTE", "fastest")
	if _, err := Load("", ""); err == nil {
		t.Error("accepted an unknown route")
	}
}
