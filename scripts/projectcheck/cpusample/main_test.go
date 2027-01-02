package main

import "testing"

func TestProgram(t *testing.T) {
	good := []string{"zig", "build-exe", "--name", "part33", "--build-root", ".", "--listen=-"}
	if n, ok := program(good, 34); !ok || n != 33 {
		t.Fatal(n, ok)
	}
	if _, ok := program(good, 33); ok {
		t.Fatal("out of range")
	}
	for _, bad := range [][]string{nil, good[:4], {"zig", "build-obj", "--name", "part33", "--listen=-"}, {"zig", "build-exe", "--name", "fixed", "--build-root", ".", "--listen=-"}} {
		if _, ok := program(bad, 34); ok {
			t.Fatal(bad)
		}
	}
}
func TestCounters(t *testing.T) {
	start, ticks, ok := counters([]byte("345 (zig) name) R 0 0 0 0 0 0 0 0 0 0 31 6 26 45 0 0 1 0 1234"))
	if !ok || ticks != 37 || start != 1234 {
		t.Fatal(start, ticks, ok)
	}
	if _, _, ok := counters([]byte("1 (zig) S")); ok {
		t.Fatal("truncated")
	}
}
