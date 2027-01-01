package main

import (
	"maps"
	"strings"
	"testing"
)

func TestGeneratedSources(t *testing.T) {
	for _, size := range []int{1, 8, 64, 256} {
		first, err := sources(size, 42)
		if err != nil {
			t.Fatal(err)
		}
		again, err := sources(size, 42)
		if err != nil || !maps.Equal(first, again) {
			t.Fatalf("unstable size %d: %v", size, err)
		}
		other, err := sources(size, 43)
		if err != nil || other["part0.zig"] == first["part0.zig"] {
			t.Fatal("seed did not affect first program", err)
		}
		if first["part0.zig"] == "" || first["fetched.tar.gz"] == "" || first["level5.zig"] == "" || first["data.bin"][1] != 2 {
			t.Fatal("missing fixture inputs")
		}
		var n int
		for k := range first {
			if strings.HasPrefix(k, "part") {
				n++
			}
		}
		if n != size {
			t.Fatalf("wanted %d programs, got %d", size, n)
		}
	}
}
