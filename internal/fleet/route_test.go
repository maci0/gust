package fleet

import (
	"context"
	"errors"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gust/internal/store"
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
		p.local.release()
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
	p.local.release()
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
	time.AfterFunc(50*time.Millisecond, p.local.release)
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
	var running, local atomic.Int32
	var wg sync.WaitGroup
	var retries atomic.Int32
	for range 100 {
		work := time.Duration(random.IntN(4)) * time.Millisecond
		wg.Go(func() {
			finished := 0
			done, err := p.Do(fixturePlan(), func(ctx context.Context) (store.Result, error) {
				if n := running.Add(1); n > limit {
					t.Errorf("%d compilers exceed the local limit", n)
				}
				defer running.Add(-1)
				finished++
				time.Sleep(work)
				return store.Result{Reply: []byte("here")}, nil
			}, func(name string, err error) {
				// The stand-in worker rejects each action it receives.
				if name == "" || err == nil {
					t.Error("incomplete retry")
				}
				retries.Add(1)
			})
			if err != nil || finished != 1 || string(done.Result.Reply) != "here" || done.Worker != "" {
				t.Errorf("finished %d times, %+v, %v", finished, done, err)
			}
			local.Add(1)
		})
	}
	wg.Wait()
	if local.Load() != 100 || down.Load() > 1 {
		t.Fatalf("%d actions, %d unavailable", local.Load(), down.Load())
	}
	if p.local.free != limit || len(p.local.first)+len(p.local.idle) != 0 {
		t.Fatalf("local slots were lost: %+v", p.local)
	}
	t.Logf("%d actions reached a worker first", retries.Load())
}

// A worker that never answers costs nothing once the client is idle.
func TestIdleClientOvertakesWorker(t *testing.T) {
	p := autoPool(t, 1, "gust-stuck")
	if _, err := p.take(); !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
	type reply struct {
		done Done
		err  error
	}
	got := make(chan reply, 1)
	go func() {
		done, err := p.Do(fixturePlan(), func(context.Context) (store.Result, error) {
			return store.Result{Reply: []byte("here")}, nil
		}, func(string, error) { t.Error("an overtaken worker is not a failure") })
		got <- reply{done, err}
	}()
	// Free the client only after the worker holds the action.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		p.local.mu.Lock()
		waiting := len(p.local.idle)
		p.local.mu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the worker never received the action")
		}
	}
	p.local.release()
	r := <-got
	if r.err != nil || r.done.Overtook != "gust-stuck" || r.done.Worker != "" || string(r.done.Result.Reply) != "here" {
		t.Fatalf("%+v %v", r.done, r.err)
	}
	start := time.Now()
	p.Close()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("closing waited %s for an overtaken worker", d)
	}
}

func TestWaitingActionsGoBeforeCopies(t *testing.T) {
	l := &limit{free: 1}
	open := func(c chan struct{}) bool {
		select {
		case <-c:
			return true
		default:
			return false
		}
	}
	held, copied, first := l.request(false), l.request(true), l.request(false)
	if !open(held) || open(copied) || open(first) {
		t.Fatal("wrong initial grants")
	}
	l.release()
	if !open(first) || open(copied) {
		t.Fatal("a copy delayed a waiting action")
	}
	l.withdraw(first) // It already owned the slot, which moves on.
	if !open(copied) {
		t.Fatal("an idle slot stayed unused")
	}
	gone := l.request(false)
	l.withdraw(gone)
	l.release()
	if l.free != 1 || open(gone) {
		t.Fatalf("lost or duplicated a slot: %+v", l)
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
	p.local.release()
	if err := <-next; !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
}

func TestCancelStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := New(ctx, Config{Route: "auto", LocalJobs: 1, Workers: []string{"gust-1"}}, nil, zig.Tool{}, "")
		p.cold = nil // Opening a worker would leave the simulated clock.
		if _, err := p.take(); !errors.Is(err, ErrLocal) {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		go func() { _, err := p.take(); done <- err }()
		go func() { _, err := p.Local(nil); done <- err }()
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
	if c, err := Load("", ""); err != nil || c.Slots() < 1 || c.Slots() > runtime.GOMAXPROCS(0) {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("GUST_ROUTE", "fastest")
	if _, err := Load("", ""); err == nil {
		t.Error("accepted an unknown route")
	}
}
