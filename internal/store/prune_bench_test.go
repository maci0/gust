package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func BenchmarkPruneReport(b *testing.B) {
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	for i := range 1000 {
		text := fmt.Sprintf("object-%04d", i)
		f := File{Path: "object", Hash: Sum([]byte(text)), Size: int64(len(text))}
		if err := s.Put(f, strings.NewReader(text)); err != nil {
			b.Fatal(err)
		}
		if err := s.Save(Sum([]byte("key"+text)), Result{Files: []File{f}}); err != nil {
			b.Fatal(err)
		}
	}
	now := time.Now().Add(2 * Grace)
	// The same fixture can run in an older checkout with separate scans.
	preview := func(limit int64) (Usage, int64, error) {
		n, err := s.Prune(limit, now, true)
		if err != nil {
			return Usage{}, 0, err
		}
		u, err := s.Usage()
		return u, n, err
	}
	if single, ok := any(s).(interface {
		PruneUsage(int64, time.Time, bool) (Usage, int64, error)
	}); ok {
		preview = func(limit int64) (Usage, int64, error) { return single.PruneUsage(limit, now, true) }
	}
	for _, limit := range []int64{0, 1 << 30} {
		b.Run(fmt.Sprintf("limit%d", limit), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				u, n, err := preview(limit)
				if err != nil || u.Actions != 1000 || u.Blobs != 1000 || (limit == 0 && n != u.Bytes) || (limit != 0 && n != 0) {
					b.Fatal(u, n, err)
				}
			}
		})
	}
}
