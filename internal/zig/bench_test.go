package zig

import (
	"os"
	"os/exec"
	"testing"
)

// BenchmarkPreflight measures separately the fixed costs incurred before
// scheduling the first job. Explicit opt-in keeps CI compiler independent.
func BenchmarkPreflight(b *testing.B) {
	name := os.Getenv("GUST_TEST_ZIG")
	if name == "" {
		b.Skip("set GUST_TEST_ZIG")
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		b.Fatal(err)
	}
	cache := b.TempDir()
	tool, err := Discover(b.Context(), exe, cache)
	if err != nil {
		b.Fatal(err)
	}
	id, err := tool.Fingerprint(cache)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("target", func(b *testing.B) {
		for b.Loop() {
			if _, err := Discover(b.Context(), exe, cache); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("toolchain", func(b *testing.B) {
		for b.Loop() {
			if got, err := tool.Fingerprint(cache); err != nil || got != id {
				b.Fatalf("invalid fingerprint %s: %v", got, err)
			}
		}
	})
	b.Run("runner", func(b *testing.B) {
		for b.Loop() {
			if _, err := tool.Runner(b.Context(), exe, cache, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
