package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gust/internal/fleet"
	"gust/internal/gocompile"
	"gust/internal/store"
)

func TestGoOptions(t *testing.T) {
	for flags, want := range map[string]bool{
		"build trimpath": false, "build -trimpath ./...": true, "-trimpath --trimpath=false": false, "-trimpath -x": false,
		"-n -trimpath": false, "-trimpath -C=/other": false, "-toolexec=custom -trimpath": false, "-trimpath -gcflags=-N": false,
		"-asmflags -x -trimpath": false, "'-trimpath=true'": true, "-overlay=map -trimpath": false,
	} {
		if goFlags(strings.Fields(flags)) != want {
			t.Errorf("flags %q want %v", flags, want)
		}
	}
}

func TestGoDriverFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GUST_CONFIG", dir+"/workers")
	t.Setenv("GUST_ROUTE", "remote")
	t.Setenv("GUST_CACHE_DIR", dir+"/cache")
	t.Setenv("GUST_VIA", "")
	t.Setenv("GUST_PROVIDER", "sortie")
	t.Setenv("BUILD_PATH_PREFIX_MAP", "")
	t.Setenv("SOURCE_DATE_EPOCH", "1")
	t.Setenv("GUST_WORKERS", "gust-unit")
	driver := filepath.Join(dir, "go")
	run := func(want int, args ...string) {
		t.Helper()
		if got := runGo(t.Context(), options{}, args); got != want {
			t.Fatalf("go %v: got %d want %d", args, got, want)
		}
	}
	run(127, "help")
	if err := os.WriteFile(driver, []byte("#!/bin/sh\nif [ \"$1\" = env ]; then echo '{}'; exit 0; fi\nexit 7\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run(7, "version")
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return
	}
	t.Setenv("GUST_WORKERS", "wrong")
	run(2, "build")
	t.Setenv("GUST_WORKERS", "off")
	run(7, "build")
	t.Setenv("GUST_WORKERS", "gust-unit")
	run(7, "build")
	t.Setenv("SOURCE_DATE_EPOCH", "-1")
	run(7, "build", "-trimpath")
	t.Setenv("SOURCE_DATE_EPOCH", "1")
	t.Setenv("GUST_CACHE_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "relative")
	t.Setenv("HOME", "")
	run(7, "build", "-trimpath")
	t.Setenv("GUST_CACHE_DIR", driver)
	run(7, "build", "-trimpath")
	t.Setenv("GUST_CACHE_DIR", dir+"/cache")
	t.Setenv("TMPDIR", driver)
	run(7, "build", "-trimpath")
	long := filepath.Join(dir, strings.Repeat("x", 108))
	if err := os.Mkdir(long, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	run(7, "build", "-trimpath")
}

func TestGoLocalCallback(t *testing.T) {
	b := goBuild{ctx: t.Context(), slots: fleet.NewLocalSlots(1), client: &build{}}
	calls := 0
	local := func(context.Context) (store.Result, error) { calls++; return store.Result{}, nil }
	b.start = func() (*gocompile.Tools, error) { return nil, errors.New("tool unavailable") }
	b.compile(rustRequest{Compiler: "compile"}, local, nil)
	b.start = func() (*gocompile.Tools, error) { return &gocompile.Tools{}, nil }
	b.compile(rustRequest{Compiler: "asm"}, local, nil)
	if calls != 2 {
		t.Fatalf("fallback count %d", calls)
	}
}
