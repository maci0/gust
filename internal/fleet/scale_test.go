package fleet

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"gust/internal/store"
	"gust/internal/worker"
)

// BenchmarkScheduler places two actions per worker and frees each stream at
// once, so it measures only the scheduler. No connection is opened.
func BenchmarkScheduler(b *testing.B) {
	for _, n := range []int{4, 64, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var names []string
			for i := range n {
				names = append(names, fmt.Sprintf("gust-%d", i))
			}
			inputs := make([]store.File, 100)
			for i := range inputs {
				inputs[i] = store.File{Hash: store.Sum([]byte{byte(i)}), Size: 1000}
			}
			for b.Loop() {
				p := newPool(context.Background(), Config{Workers: names, Route: "remote"}, nil, worker.Hello{})
				var wg sync.WaitGroup
				for range 2 * n {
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
			b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*2*n), "us/action")
		})
	}
}
