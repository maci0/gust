package fleet

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"

	"gust/internal/store"
	"gust/internal/worker"
)

func fleetOf(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("gust-%d", i)
	}
	return names
}

func someInputs(n int) []store.File {
	inputs := make([]store.File, n)
	for i := range inputs {
		inputs[i] = store.File{Hash: store.Sum(fmt.Append(nil, i)), Size: 1000}
	}
	return inputs
}

func TestUnusedMachinesCostNothing(t *testing.T) {
	names := fleetOf(100_000)
	p := newPool(t.Context(), Config{Workers: names, Route: "remote"}, nil, worker.Hello{})
	var held []*slot
	for i := range 50 {
		s, err := p.take(nil)
		if err != nil || s.host.name != names[i] {
			t.Fatal("did not use the next unused machine", err)
		}
		held = append(held, s)
	}
	for _, s := range held {
		p.release(s, nil, nil, nil)
	}
	if len(p.hosts) != 50 {
		t.Fatalf("50 jobs touched %d machines", len(p.hosts))
	}
}

// Machines fail and return at random. No job may be lost, no stream may run
// two jobs, and the indexes must describe every machine exactly.
func TestLargeFleetWithRandomFailures(t *testing.T) {
	const machines, jobs = 300, 5000
	p := newPool(t.Context(), Config{Workers: fleetOf(machines), Route: "remote"}, nil, worker.Hello{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	running := map[*slot]bool{}
	served, refused := 0, 0
	for i := range jobs {
		random := rand.New(rand.NewPCG(7, uint64(i)))
		wg.Go(func() {
			s, err := p.take(nil)
			mu.Lock()
			if err != nil {
				refused++
				mu.Unlock()
				return
			}
			if running[s] {
				t.Error("one stream runs two jobs")
			}
			running[s] = true
			served++
			mu.Unlock()
			var failed error
			if random.IntN(20) == 0 {
				failed = errors.New("machine lost")
			}
			mu.Lock()
			delete(running, s)
			mu.Unlock()
			p.release(s, failed, nil, nil)
		})
	}
	wg.Wait()
	if served+refused != jobs || served < machines {
		t.Fatalf("%d served, %d refused of %d", served, refused, jobs)
	}
	if p.active != 0 || p.waiting.Len() != 0 {
		t.Fatalf("%d active and %d waiting after the last job", p.active, p.waiting.Len())
	}
	indexed := 0
	for _, x := range []*index{&p.ready, &p.openable} {
		for load, group := range x.byLoad {
			for at, h := range group {
				if indexed++; h.in != x || h.at != at || h.active != load || h.idle() == nil {
					t.Fatalf("%s is in the wrong place", h.name)
				}
			}
		}
	}
	healthy := 0
	for _, h := range p.hosts {
		if h.idle() != nil {
			healthy++
		}
	}
	if indexed != healthy {
		t.Fatalf("%d machines indexed, %d can work", indexed, healthy)
	}
}

func TestWaitingJobTriesAnotherMachine(t *testing.T) {
	p := autoPool(t, 1, "gust-down", "gust-lost", "gust-ok")
	if _, err := p.take(nil); !errors.Is(err, ErrLocal) {
		t.Fatal(err)
	}
	s, err := p.take(nil)
	if err != nil || s.host.name != "gust-ok" {
		t.Fatal("a job waited although a machine was available", err)
	}
	p.release(s, nil, nil, nil)
}

// BenchmarkWorkerCommand compares repeated full checks with the first and
// subsequent commands of a pool. No executable or connection is needed.
func BenchmarkWorkerCommand(b *testing.B) {
	for _, n := range []int{4, 100_000, 1_000_000} {
		c := Config{Workers: fleetOf(n), LocalJobs: 1}
		h := &host{name: c.Workers[0]}
		for _, mode := range []string{"standalone", "first", "repeat"} {
			b.Run(fmt.Sprintf("machines=%d/%s", n, mode), func(b *testing.B) {
				ctx := b.Context()
				var p *Pool
				if mode == "repeat" {
					p = newPool(ctx, c, nil, worker.Hello{})
					defer p.cancel()
					if _, err := p.destination(h); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportAllocs()
				for b.Loop() {
					var d destination
					var err error
					switch mode {
					case "standalone":
						d, err = c.destination(h.name)
					case "first":
						p = newPool(ctx, c, nil, worker.Hello{})
						d, err = p.destination(h)
						p.cancel()
					case "repeat":
						d, err = p.destination(h)
					}
					if err != nil || d.arguments("true")[2] != h.name {
						b.Fatal("wrong worker", err)
					}
				}
			})
		}
	}
}

// BenchmarkScheduler places jobs that finish at once, so it measures only the
// scheduler. No connection is opened.
func BenchmarkScheduler(b *testing.B) {
	inputs := someInputs(100)
	for _, machines := range []int{4, 64, 1000, 10_000, 100_000, 1_000_000} {
		names := fleetOf(machines)
		b.Run(fmt.Sprintf("machines=%d", machines), func(b *testing.B) {
			const jobs = 20_000
			for b.Loop() {
				p := newPool(context.Background(), Config{Workers: names, Route: "remote"}, nil, worker.Hello{})
				var wg sync.WaitGroup
				for range jobs {
					wg.Go(func() {
						s, err := p.take(inputs)
						if err != nil {
							b.Error(err)
							return
						}
						p.release(s, nil, inputs, nil)
					})
				}
				wg.Wait()
				p.cancel()
			}
			b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*jobs), "us/job")
		})
	}
}
