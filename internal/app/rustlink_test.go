package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/fleet"
	"gust/internal/rustcompile"
	"gust/internal/store"
	"gust/internal/traditional"
)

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
