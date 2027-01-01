package zig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This test file also runs on the previous implementation for comparison.
func BenchmarkHeaderNotes(b *testing.B) {
	for _, count := range []int{0, 128} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			dir := b.TempDir()
			var source strings.Builder
			source.WriteString("#define HEADER \"config.h\"\n#include HEADER\n")
			for i := range count {
				fmt.Fprintf(&source, "#define LOG_%d \"ordinary/%d.log\"\n", i, i)
			}
			for path, data := range map[string]string{"test.c": source.String(), "config.h": "#define VALUE 1\n"} {
				if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
					b.Fatal(err)
				}
			}
			p := Plan{Dir: dir, Cache: filepath.Join(dir, "cache"), Foreign: &Foreign{Search: []string{filepath.Join(dir, "one"), filepath.Join(dir, "two")}}}
			report := Report{Inputs: []string{"\x01test.c", "\x01config.h"}}
			start := time.Now().Add(time.Hour)
			b.ReportAllocs()
			var factsPerCall int
			for b.Loop() {
				facts, err := p.Observe(Tool{Lib: "/zig/lib"}, report, nil, start, nil)
				if err != nil {
					b.Fatal(err)
				}
				factsPerCall = len(facts)
			}
			b.ReportMetric(float64(factsPerCall), "facts/op")
		})
	}
}
