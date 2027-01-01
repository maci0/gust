package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRebrewCancelWhileWriterOpen(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	defer reader.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- readRebrewResult(ctx, reader, new(any), 1024) }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted incomplete frame after cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker slot stayed busy after cancellation")
	}
}

func TestRebrewStockChildren(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	for _, key := range []string{rebrewSocketEnv, rebrewActionSocketEnv, "GUST_ROUTE", "GUST_VIA", "GUST_WORKER_SLOTS", "GUST_PROVIDER"} {
		t.Setenv(key, "")
	}
	t.Setenv("PATH", root)
	t.Setenv("GUST_CONFIG", filepath.Join(root, "empty"))
	t.Setenv("GUST_REBREW", "sortie")
	t.Setenv("GUST_WORKERS", "gust-fixture")
	t.Setenv("PYTHONPATH", "explicit")
	t.Setenv("CCACHE_PREFIX", "original")
	if err := os.WriteFile("rebrew-project.toml", nil, 0600); err != nil {
		t.Fatal(err)
	}
	child := `#!/bin/sh
set -eu
test -S "$GUST_REBREW_SOCKET"
test "$GUST_REBREW_SOCKET" = "$REBREW_ACTION_SOCKET"
dir=${REBREW_ACTION_SOCKET%/*}
test "$PYTHONPATH" = "explicit:$dir"
test -s "$dir/rebrew/__init__.py"
echo "$dir" > private-dir
exit 19
`
	for _, tool := range []string{"rebrew", "cmake"} {
		if err := os.WriteFile(tool, []byte(child), 0700); err != nil {
			t.Fatal(err)
		}
		var status int
		if tool == "cmake" {
			status = runCPP(t.Context(), options{}, tool, []string{"--build", "."})
		} else {
			status = runRebrew(t.Context(), options{}, []string{"verify"})
		}
		dir, err := os.ReadFile("private-dir")
		if status != 19 || err != nil || len(dir) < 2 {
			t.Fatalf("%s: exit %d, %v", tool, status, err)
		}
		if _, err := os.Stat(string(dir[:len(dir)-1])); !os.IsNotExist(err) {
			t.Fatalf("%s leaked its socket directory: %v", tool, err)
		}
		if os.Getenv("PYTHONPATH") != "explicit" {
			t.Fatal("changed parent environment")
		}
	}
	t.Setenv("GUST_REBREW", "off")
	if err := os.WriteFile("cmake", []byte("#!/bin/sh\ntest \"$PYTHONPATH\" = explicit\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if code := runCPP(t.Context(), options{local: true}, "cmake", []string{"--build", "."}); code != 0 {
		t.Fatal(code)
	}
}
