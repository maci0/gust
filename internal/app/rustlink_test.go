package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gust/internal/fleet"
	"gust/internal/rustcompile"
	"gust/internal/store"
	"gust/internal/traditional"
)

func TestDirectRustLinkJSON(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native Rust linker selection")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GUST_LINKER", "auto")
	t.Setenv("GUST_INTERNAL_DEPTH", "")
	if err := os.WriteFile(filepath.Join(dir, "rustc"), []byte("#!/bin/sh\nexit 17\n"), 0700); err != nil {
		t.Fatal(err)
	}
	trace, err := os.CreateTemp(dir, "trace")
	if err != nil {
		t.Fatal(err)
	}
	defer trace.Close()
	stderr := os.Stderr
	defer func() { os.Stderr = stderr }()
	os.Stderr = trace
	if code := Main(t.Context(), []string{"--local", "--trace=json", "rustc", "-Clinker=cc", "main.rs"}, "", ""); code != 17 {
		t.Fatalf("lost compiler status: %d", code)
	}
	data, err := os.ReadFile(trace.Name())
	var decision struct{ Event, Command, Name, Reason string }
	if err != nil || json.Unmarshal(data, &decision) != nil || decision.Event != "linker" || decision.Command != "rustc" ||
		decision.Name != "default" || decision.Reason != "explicit Rust linker settings" {
		t.Fatalf("missing explicit linker decision: %s (%v)", data, err)
	}
}

func TestRustLinkLocal(t *testing.T) {
	args := strings.Fields("--crate-name sample --crate-type bin --emit=dep-info,link --out-dir /tmp/target --error-format=json --json=artifacts main.rs")
	if _, err := rustcompile.Parse(args); err != nil {
		t.Fatal(err)
	}
	b := rustBuild{Context: t.Context(), localSlots: fleet.NewLocalSlots(1)}
	executed := 0
	r := b.compile(rustRequest{Args: args, Env: []string{traditional.RustLinkDir + "=/alias"}},
		func(context.Context) (store.Result, error) {
			executed++
			return store.Result{}, nil
		}, nil)
	if r != nil || executed != 1 {
		t.Fatal("a fast link must use exactly one local slot")
	}
}

func TestRustLinkAlias(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(traditional.RustLinkDir, dir)
	name := os.Args[0]
	defer func() { os.Args[0] = name }()
	os.Args[0] = filepath.Join(dir, traditional.RustLinkWrapper)
	if code := Main(t.Context(), nil, "", ""); code != 2 {
		t.Fatalf("missing compiler returned %d", code)
	}
}
