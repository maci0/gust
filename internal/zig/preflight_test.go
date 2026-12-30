package zig

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// A FIFO proves that the independent compiler probes overlap without making
// performance a pass condition. Only the test timeout depends on the clock.
func TestPreflight(t *testing.T) {
	root := scratch(t)
	cache := scratch(t)
	exe := filepath.Join(root, "zig")
	if err := syscall.Mkfifo(filepath.Join(root, "ready"), 0600); err != nil {
		t.Fatal(err)
	}
	put(t, root, "lib/std.zig", "source")
	put(t, root, "zig", `#!/bin/sh
set -eu
r=$TEST_ROOT
case "$1" in
  env)
    printf '    .zig_exe = "%s/zig",\n    .lib_dir = "%s/lib",\n    .global_cache_dir = "%s/cache",\n' "$r" "$r" "$r"
    printf '    .version = "0.17.1",\n    .target = "x86_64-linux-musl",\n' ;;
  run)
    if test "$WAIT_FOR_MAKER" = 1; then read -r marker < "$r/ready"; fi
    printf '%s\n%s\n' "$TEST_TRIPLE" "$TEST_CPU" ;;
  build)
    test "$2" = --gust-find-maker
    echo ready > "$r/ready"
    printf 'info: %s/cache/o/0123456789abcdef0123456789abcdef/maker build --zig-lib=%s/lib --zig=%s/zig --global-cache=%s/cache --seed=0x1234 --gust-find-maker\n' "$r" "$r" "$r" "$r" ;;
  *) exit 1 ;;
esac
`)
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_ROOT", root)
	t.Setenv("TEST_TRIPLE", "x86_64-linux-musl")
	t.Setenv("TEST_CPU", "baseline+aes")
	t.Setenv("WAIT_FOR_MAKER", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tool, id, runner, err := Preflight(ctx, exe, cache, "/shim", []string{"test"})
	if err != nil || id == "" || runner == nil || !slices.Contains(runner.Args, "--zig=/shim") || runner.Args[len(runner.Args)-1] != "test" || tool.CPU != "baseline+aes" {
		t.Fatalf("graph preflight %v, %s, %v, %v", tool, id, runner, err)
	}
	t.Setenv("WAIT_FOR_MAKER", "0")
	t.Setenv("TEST_CPU", "baseline")
	direct, again, cmd, err := Preflight(ctx, exe, cache, "", nil)
	if err != nil || again != id || cmd != nil || direct.CPU != "baseline" {
		t.Fatalf("direct preflight %v, %s, %v, %v", direct, again, cmd, err)
	}
	t.Setenv("TEST_TRIPLE", "aarch64-linux-musl")
	if _, _, _, err := Preflight(ctx, exe, cache, "", nil); err == nil {
		t.Fatal("native target mismatch ignored")
	}
}
