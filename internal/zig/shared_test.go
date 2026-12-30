package zig

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gust/internal/store"
)

func TestSharedSources(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("one.zig", `const c = @import("common.zig");`)
	write("two.zig", `const c = @import("common.zig"); const d = @embedFile("data.txt");`)
	write("common.zig", `pub const x = 1;`)
	write("bad.zig", `const c = @import("common.zig"); const d = @import(name);`)
	write("data.txt", "data")

	var shared Sources
	tool := Tool{Version: "0.17.1", Target: "x86_64-linux-musl", CPU: "x86_64"}
	key := func(root string) string {
		t.Helper()
		args := []string{"build-obj", root}
		want, err := PlanCompile(tool, "id", dir, args, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := shared.Plan(tool, "id", dir, args, false)
		if err != nil || got.Key() != want.Key() {
			t.Fatalf("%s: a shared read changed the action: %v", root, err)
		}
		return got.Key()
	}
	remembered := func(name string) bool {
		e := shared.seen[filepath.Join(dir, name)]
		return e != nil && e.valid
	}

	key("one.zig")
	if remembered("common.zig") {
		t.Fatal("remembered a file that had just been written")
	}
	time.Sleep(store.Settled + 100*time.Millisecond)
	first, second := key("one.zig"), key("two.zig")
	if !remembered("common.zig") || !remembered("one.zig") {
		t.Fatal("a settled file was not remembered")
	}

	// Many actions may plan at the same time.
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := shared.Plan(tool, "id", dir, []string{"build-obj", "two.zig"}, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	// A file with an unsupported import stays unsupported when remembered.
	for range 2 {
		if _, err := shared.Plan(tool, "id", dir, []string{"build-obj", "bad.zig"}, false); err == nil {
			t.Fatal("accepted a computed import")
		}
	}

	// Same size, same modification time, different content.
	common := filepath.Join(dir, "common.zig")
	info, err := os.Stat(common)
	if err != nil {
		t.Fatal(err)
	}
	write("common.zig", `pub const x = 2;`)
	if err := os.Chtimes(common, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if key("one.zig") == first || key("two.zig") == second {
		t.Fatal("missed an edit that restored the modification time")
	}

	// Replacing the file and removing it are both noticed.
	write("new.zig", `pub const x = 1;`)
	if err := os.Rename(filepath.Join(dir, "new.zig"), common); err != nil {
		t.Fatal(err)
	}
	if key("one.zig") != first {
		t.Fatal("restored content did not restore the key")
	}
	if err := os.Remove(common); err != nil {
		t.Fatal(err)
	}
	if _, err := shared.Plan(tool, "id", dir, []string{"build-obj", "one.zig"}, false); err == nil {
		t.Fatal("used a remembered file that no longer exists")
	}
}
