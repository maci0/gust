package fleet

import (
	"fmt"
	"testing"

	"gust/internal/resultindex"
	"gust/internal/store"
	"gust/internal/zig"
)

type directorySample struct {
	pool     *Pool
	keys     []string
	records  int
	requests int64
}

// The first experiment keeps the number of records fixed. The second
// keeps enrollment fixed and varies the number of copies of one result.
func directorySamples(run func(name string, positions, copies int)) {
	for _, n := range discoverySizes {
		run(fmt.Sprintf("range/%d", n), n, 0)
	}
	for _, n := range []int{1, 16, 17, 257, 1025} {
		run(fmt.Sprintf("copies/%d", n), 100000000, n)
	}
}

func newDirectorySample(t testing.TB, positions, copies int) directorySample {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("HOME", home)
	p := New(t.Context(), discoveryConfig(positions), nil, zig.Tool{}, "")
	t.Cleanup(p.Close)
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	add, mul := store.Sum([]byte("addition")), store.Sum([]byte("multiplication"))
	publish := func(key string, position int) {
		if err := p.recordResult(t.Context(), key, fmt.Sprintf("gust-%d", position)); err != nil {
			t.Fatal(err)
		}
	}
	if copies == 0 {
		publish(add, 1)
		publish(add, positions)
		publish(mul, positions)
		return directorySample{p, []string{add, mul}, 3, 1}
	}
	for i := 1; i <= copies; i++ {
		publish(add, i)
	}
	return directorySample{p, []string{add}, copies, int64(1 + copies/resultindex.PageSize)}
}

func (s directorySample) read(t testing.TB) {
	p := s.pool
	before := p.directoryRequests.Load()
	pages, err := p.lookupResults(t.Context(), s.keys)
	if err != nil {
		t.Fatal(err)
	}
	defer pages.Close()
	var examined int
	for _, key := range s.keys {
		page := pages.First[key]
		for {
			if len(page) > resultindex.PageSize {
				t.Fatal("oversized directory page")
			}
			examined += len(p.holders(page))
			if len(page) < resultindex.PageSize {
				break
			}
			page, err = pages.More(t.Context(), key)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if requests := p.directoryRequests.Load() - before; requests != s.requests || examined != s.records {
		t.Fatalf("read %d records with %d requests, want %d with %d", examined, requests, s.records, s.requests)
	}
}

func TestDirectoryCostBounds(t *testing.T) {
	directorySamples(func(name string, positions, copies int) {
		t.Run(name, func(t *testing.T) {
			s := newDirectorySample(t, positions, copies)
			s.read(t)
			s.read(t)
			if s.pool.WorkersRequested() != 0 || len(s.pool.positions) != 1 {
				t.Fatal("lookup materialized idle workers")
			}
		})
	})
}

func BenchmarkResultDirectory(b *testing.B) {
	directorySamples(func(name string, positions, copies int) {
		b.Run(name, func(b *testing.B) {
			s := newDirectorySample(b, positions, copies)
			s.read(b)
			b.ReportAllocs()
			for b.Loop() {
				s.read(b)
			}
			b.ReportMetric(float64(s.records), "records/op")
			b.ReportMetric(float64(s.requests), "requests/op")
		})
	})
}
