package fleet

import (
	"context"
	wire "encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gust/internal/resultindex"
	"gust/internal/store"
	"gust/internal/zig"
)

func TestMatchReportedResults(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		for _, names := range [][]string{{"gust-a", "gust-b"}, {"gust-b", "gust-a"}} {
			p := New(t.Context(), Config{Workers: names, LocalJobs: 1}, nil, zig.Tool{}, "")
			add := &resultJob{holders: p.holders([]resultLocation{{Name: "gust-a"}, {Name: "gust-b"}})}
			mul := &resultJob{holders: p.holders([]resultLocation{{Name: "gust-b"}})}
			jobs := []*resultJob{add, mul}
			if reverse {
				slices.Reverse(jobs)
			}
			p.match(jobs)
			if add.assigned.name != "gust-a" || mul.assigned.name != "gust-b" || p.WorkersRequested() != 2 || p.active != 0 {
				t.Fatal("reserved scarce copy for flexible job", reverse, names)
			}
			p.Close()
		}
	}
}

func TestMatchAugmentingPathAndBusyHolders(t *testing.T) {
	p := New(t.Context(), Config{Workers: fleetOf(4), LocalJobs: 1}, nil, zig.Tool{}, "")
	defer p.Close()
	job := func(a, b int) *resultJob { return &resultJob{holders: []holder{{order: a}, {order: b}}} }
	jobs := []*resultJob{job(0, 1), job(1, 2), job(0, 1)}
	p.match(jobs)
	if p.WorkersRequested() != 3 || jobs[1].assigned.order != 2 {
		t.Fatal("did not move the middle job to its other holder")
	}
	only := &resultJob{holders: []holder{{order: 2}}}
	flexible := job(2, 3)
	p.match([]*resultJob{only, flexible})
	if only.assigned.order != 2 || only.assigned.reads != 2 || flexible.assigned.order != 3 {
		t.Fatal("busy copy lost or idle copy skipped")
	}
	// An ordinary compilation can later use the same machine.
	first := p.discovery.sparse[0]
	if p.host() != first || p.WorkersRequested() != 4 || p.readHost(0) != first {
		t.Fatal("duplicated an existing connection")
	}
}

var discoverySizes = []int{2, 10000, 100000, 1000000, 10000000, 100000000, 1000000000}

func discoveryConfig(n int) Config {
	return Config{Workers: []string{fmt.Sprintf("[gust-1..gust-%d]", n), "gust-extra"}, LocalJobs: 1}
}

func TestSparseDiscovery(t *testing.T) {
	for _, n := range discoverySizes {
		p := New(t.Context(), discoveryConfig(n), nil, zig.Tool{}, "")
		last := fmt.Sprintf("gust-%d", n)
		page := []resultLocation{{Name: "gust-0"}, {Name: "gust-01"}, {Name: last}, {Name: "gust-extra"}, {Name: p.config.Workers[0]}}
		candidates := p.holders(page)
		if len(candidates) != 2 || candidates[0].order != n-1 || candidates[1].order != n {
			t.Fatal(n, candidates)
		}
		p.match([]*resultJob{{holders: candidates}, {holders: candidates[:1]}})
		if p.WorkersRequested() != 2 || len(p.hosts) != 0 || len(p.positions) != 1 {
			t.Fatal("materialized unused enrollment", n)
		}
		for _, h := range p.discovery.sparse {
			if _, err := p.destination(h); err != nil {
				t.Fatal(n, err)
			}
		}
		p.Close()
	}
}

// Construct the same successful reply as the Zig protocol fixture. No
// compiler or compiler installation exists on this isolated worker.
func seedResult(t *testing.T, name string, plan zig.Plan) {
	t.Helper()
	s, err := store.Open(filepath.Join(os.Getenv("HOME"), "reads", name))
	if err != nil {
		t.Fatal(err)
	}
	var reply []byte
	frame := func(tag uint32, data []byte) {
		reply = wire.LittleEndian.AppendUint32(reply, tag)
		reply = wire.LittleEndian.AppendUint32(reply, uint32(len(data)))
		reply = append(reply, data...)
	}
	frame(0, []byte(plan.Version))
	frame(6, []byte("\x05input.zig"))
	frame(2, make([]byte, 17))
	frame(1, make([]byte, 8))
	f := store.File{Path: "input.o", Hash: store.Sum([]byte("result")), Size: 6}
	if err := s.Put(f, strings.NewReader("result")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(plan.Key(), store.Result{Reply: reply, Files: []store.File{f}}); err != nil {
		t.Fatal(err)
	}
}

func TestResultArrivalBatches(t *testing.T) {
	const a, b = "gust-read-a", "gust-read-b"
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("separate=%v", split), func(t *testing.T) {
			p := fakePool(t, b, a)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			add, mul := fixturePlan(), fixturePlan()
			mul.Args = append(mul.Args, "-Osmall")
			seed := func(name string, plans ...zig.Plan) {
				t.Helper()
				for _, plan := range plans {
					seedResult(t, name, plan)
					if err := p.recordResult(p.ctx, plan.Key(), name); err != nil {
						t.Fatal(err)
					}
				}
			}
			seed(a, add)
			seed(b, add, mul)
			q := next(t, p)
			aj := &resultJob{key: add.Key(), action: add.Action, done: make(chan struct{})}
			mj := &resultJob{key: mul.Key(), action: mul.Action, done: make(chan struct{})}
			run := func(batch ...*resultJob) {
				q.lookupBatchKeys(batch)
				for _, j := range batch {
					if !j.result.Cached || !j.result.Discovered || j.result.Sent != 0 {
						t.Fatal(j.result)
					}
					q.RememberResult(j.key, j.result)
				}
			}
			wantAdd, requests := a, int64(3)
			if split {
				run(aj)
				run(mj)
				wantAdd, requests = b, 4
			} else {
				run(aj, mj)
			}
			stats := q.DiscoveryStats()
			if aj.result.Worker != wantAdd || mj.result.Worker != b || stats.DirectoryRequests != requests || stats.ResultHits != 2 || stats.ResultFetches != 2 || stats.ResultMisses != 0 {
				t.Fatalf("add=%s mul=%s stats=%+v", aj.result.Worker, mj.result.Worker, stats)
			}
		})
	}
}

func TestDiscoverAfterOutage(t *testing.T) {
	for _, via := range []bool{false, true} {
		t.Run(fmt.Sprint(via), func(t *testing.T) {
			p := fakePool(t, "gust-down", "gust-read-ok")
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			if via {
				behindGateway(t, p)
			}
			plan := fixturePlan()
			seedResult(t, "gust-read-ok", plan)
			for _, name := range p.config.Workers {
				if err := p.recordResult(p.ctx, plan.Key(), name); err != nil {
					t.Fatal(err)
				}
			}
			result := p.discover(plan.Key(), plan.Action)
			if result.Worker != "gust-read-ok" || !result.Cached || !result.Discovered || result.Sent != 0 || result.Received != 6 {
				t.Fatal("did not try another copy", result)
			}
			contacts(t, "gust-down", "gust-read-ok")
			pages, err := p.lookupResults(p.ctx, []string{plan.Key()})
			if err != nil {
				t.Fatal(err)
			}
			defer pages.Close()
			if len(pages.First[plan.Key()]) != 2 || p.DiscoveryStats().ResultMisses != 0 {
				t.Fatal("transient failure removed a valid record")
			}
			if via {
				logins(t, "relay")
			}
		})
	}
}

func TestDiscoverLaterPage(t *testing.T) {
	p := fakePool(t, "gust-read-0")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	plan := fixturePlan()
	key := plan.Key()
	for i := range 1025 {
		if err := p.recordResult(p.ctx, key, fmt.Sprintf("gust-read-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// The directory's iteration order is immaterial. Select the last
	// actual member so no earlier page contains an enrolled copy.
	pages, err := p.lookupResults(p.ctx, []string{key})
	if err != nil {
		t.Fatal(err)
	}
	page := pages.First[key]
	count := len(page)
	for len(page) == resultindex.PageSize {
		page, err = pages.More(p.ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		count += len(page)
	}
	pages.Close()
	if count != 1025 || len(page) != 1 {
		t.Fatal(count, len(page))
	}
	name := page[0].Name
	seedResult(t, name, plan)
	p.config.Workers = []string{name}
	other := next(t, p)
	got := other.discover(key, plan.Action)
	if got.Worker != name || !got.Discovered || other.WorkersRequested() != 1 {
		t.Fatal("lost the last valid location", name, got)
	}
	contacts(t, name)
}

func TestCompetingResultsBeyondFirstPage(t *testing.T) {
	for _, hidden := range []string{"alternative", "only"} {
		t.Run(hidden, func(t *testing.T) {
			p := fakePool(t, "gust-read-0")
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			add, mul := fixturePlan(), fixturePlan()
			mul.Args = append(mul.Args, "-Osmall")
			for i := range resultindex.PageSize + 1 {
				if err := p.recordResult(p.ctx, add.Key(), fmt.Sprintf("gust-read-%d", i)); err != nil {
					t.Fatal(err)
				}
			}
			pages, err := p.lookupResults(p.ctx, []string{add.Key()})
			if err != nil {
				t.Fatal(err)
			}
			last, err := pages.More(p.ctx, add.Key())
			pages.Close()
			if err != nil || len(last) != 1 || len(pages.First[add.Key()]) != resultindex.PageSize {
				t.Fatal(last, err)
			}
			b, a := pages.First[add.Key()][0].Name, last[0].Name
			p.config.Workers = []string{b, a}
			if hidden == "only" {
				// Only the second page identifies an enrolled addition worker.
				b = "gust-read-extra"
				p.config.Workers = []string{a, b}
			}
			q := next(t, p)
			seedResult(t, a, add)
			seedResult(t, b, mul)
			if err := q.recordResult(q.ctx, mul.Key(), b); err != nil {
				t.Fatal(err)
			}
			if hidden == "only" {
				seedResult(t, a, mul)
				if err := q.recordResult(q.ctx, mul.Key(), a); err != nil {
					t.Fatal(err)
				}
			} else {
				seedResult(t, b, add)
			}
			aj := &resultJob{key: add.Key(), action: add.Action, done: make(chan struct{})}
			mj := &resultJob{key: mul.Key(), action: mul.Action, done: make(chan struct{})}
			q.lookupBatchKeys([]*resultJob{aj, mj})
			if aj.result.Worker != a || mj.result.Worker != b || q.DiscoveryStats().ResultFetches != 2 {
				t.Fatalf("add %s mul %s, want %s and %s", aj.result.Worker, mj.result.Worker, a, b)
			}
		})
	}
}

func TestManyResultsOneFailedProvider(t *testing.T) {
	p := fakePool(t, "gust-down", "gust-read-ok")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const n = 12
	var jobs []*resultJob
	for i := range n {
		plan := fixturePlan()
		plan.Args = append(plan.Args, fmt.Sprint(i))
		key := plan.Key()
		if err := p.recordResult(p.ctx, key, "gust-down"); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, &resultJob{key: key, action: plan.Action, done: make(chan struct{})})
	}
	p.lookupBatchKeys(jobs)
	if stats := p.DiscoveryStats(); stats.ResultFetches != 1 || stats.ResultMisses != 0 {
		t.Fatalf("one failed provider should be opened once with no confirmed misses: %+v", stats)
	}
	if got := p.discover(jobs[0].key, jobs[0].action); got.Worker != "" || p.DiscoveryStats().ResultFetches != 1 {
		t.Fatal("retried a failed holder")
	}
	contacts(t, "gust-down")
	s, err := p.take(nil)
	if err != nil || s.host.name != "gust-read-ok" {
		t.Fatal("scheduled compilation on the known failed provider", s, err)
	}
	p.release(s, nil, nil, nil)
	for _, j := range jobs {
		pages, err := p.lookupResults(p.ctx, []string{j.key})
		if err != nil {
			t.Fatal(err)
		}
		pages.Close()
		if len(pages.First[j.key]) != 1 {
			t.Fatal("dropped an unreachable holder")
		}
	}
}

func TestCacheMissKeepsProvider(t *testing.T) {
	p := fakePool(t, "gust-read-ok")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	plan := fixturePlan()
	for i := range 2 {
		plan.Args = append(plan.Args, fmt.Sprint(i))
		if i == 1 {
			seedResult(t, "gust-read-ok", plan)
		}
		if err := p.recordResult(p.ctx, plan.Key(), "gust-read-ok"); err != nil {
			t.Fatal(err)
		}
		if got := p.discover(plan.Key(), plan.Action); got.Discovered != (i == 1) {
			t.Fatal("miss poisoned another key", i, got)
		}
	}
	contacts(t, "gust-read-ok")
}

func TestDiscoveryFailureDiagnostics(t *testing.T) {
	for _, route := range []string{"remote", "auto"} {
		t.Run(route, func(t *testing.T) {
			base := fakePool(t, "gust-down")
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			base.config.Route = route
			p := next(t, base)
			plan := fixturePlan()
			if err := p.recordResult(p.ctx, plan.Key(), "gust-down"); err != nil {
				t.Fatal(err)
			}
			var compiled, retries, unavailable int
			check := func(name string, err error) {
				if name != "gust-down" || err == nil {
					t.Errorf("missing failure detail: %q: %v", name, err)
				}
			}
			p.Unavailable = func(name string, err error) { check(name, err); unavailable++ }
			for range 2 {
				done, err := p.DoZig(plan.Key(), plan, func(context.Context) (store.Result, error) {
					compiled++
					return store.Result{}, nil
				}, func(name string, err error) { check(name, err); retries++ })
				if err != nil || done.Worker != "" {
					t.Fatal("no local fallback", err, done)
				}
			}
			if compiled != 2 || p.active != 0 || (route == "remote" && (retries != 2 || unavailable != 0)) || (route == "auto" && (retries != 0 || unavailable != 1)) {
				t.Fatalf("compiled %d, retry %d, unavailable %d, active %d", compiled, retries, unavailable, p.active)
			}
			contacts(t, "gust-down")
		})
	}
}

func TestDiscoveryCancellationAndLocalRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := busyGateway(t, t.Context(), 1)
		defer p.Close()
		done := make(chan error, 1)
		plan := fixturePlan()
		go func() {
			_, err := p.DoZig(plan.Key(), plan, func(context.Context) (store.Result, error) { return store.Result{}, nil }, nil)
			done <- err
		}()
		synctest.Wait()
		p.local.release()
		if err := <-done; err != nil || p.DiscoveryStats().ResultLookups != 0 || p.WorkersRequested() != 0 {
			t.Fatal("cold gateway opened", err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if _, err := p.DoZig(plan.Key(), plan, func(context.Context) (store.Result, error) { return store.Result{}, nil }, nil); err != nil || p.DiscoveryStats().ResultLookups != 0 || p.WorkersRequested() != 0 {
			t.Fatal("expired empty queue was mistaken for a connected gateway", err)
		}
		h := p.reserveRead(1)
		h.readGate <- struct{}{}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			_, err := p.readResult(ctx, h, &resultJob{key: plan.Key(), action: plan.Action})
			done <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || h.reads != 0 || p.discovery.fetches.Load() != 0 {
			t.Fatal("cancelled job kept a claim", err)
		}
		<-h.readGate
	})
}

func TestDiscoveryCoalescesKeys(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		p := New(t.Context(), Config{Workers: fleetOf(2), Route: "remote"}, nil, zig.Tool{}, "")
		defer p.Close()
		plan := fixturePlan()
		for i := range 600 {
			go p.discover(store.Sum(fmt.Append(nil, i%300)), plan.Action)
		}
		synctest.Wait()
		time.Sleep(5 * time.Millisecond)
		synctest.Wait()
		if p.discovery.lookups.Load() != 300 || len(p.discovery.active) != 0 || p.WorkersRequested() != 0 {
			t.Fatal("duplicate lookups, unfinished jobs or needless opens", p.DiscoveryStats())
		}
	})
}

func BenchmarkResultMatching(b *testing.B) {
	for _, n := range discoverySizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			p := New(b.Context(), discoveryConfig(n), nil, zig.Tool{}, "")
			defer p.Close()
			if err := p.validate(); err != nil {
				b.Fatal(err)
			}
			first, last := resultLocation{Name: "gust-1"}, resultLocation{Name: fmt.Sprintf("gust-%d", n)}
			b.ReportAllocs()
			for b.Loop() {
				add := &resultJob{holders: p.holders([]resultLocation{first, last})}
				mul := &resultJob{holders: p.holders([]resultLocation{last})}
				p.match([]*resultJob{add, mul})
				if add.assigned.name != first.Name || mul.assigned.name != last.Name {
					b.Fatal(n)
				}
				add.assigned.reads--
				mul.assigned.reads--
			}
			b.ReportMetric(float64(p.WorkersRequested()), "positions")
		})
	}
}
