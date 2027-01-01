package resultindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gust/internal/store"
)

func digest(s string) string { return store.Sum([]byte(s)) }

func private(t *testing.T) Directory {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CACHE_HOME", root)
	d, err := Open(digest("route"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func getOne(t *testing.T, d Directory, key string) Location {
	t.Helper()
	s, first, err := d.Begin(t.Context(), []string{key})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(first[key]) != 1 {
		t.Fatalf("expected one holder, got %v", first[key])
	}
	return first[key][0]
}

func TestConditionalForget(t *testing.T) {
	d := private(t)
	key := digest("answer")
	ctx := t.Context()
	if err := d.Record(ctx, key, "gust-1"); err != nil {
		t.Fatal(err)
	}
	old := getOne(t, d, key)
	for range 20 {
		errs := make(chan error, 2)
		go func() { errs <- d.Record(ctx, key, old.Name) }()
		go func() { errs <- d.Forget(ctx, key, old) }()
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		fresh := getOne(t, d, key)
		if old == fresh || fresh.Name != old.Name {
			t.Fatal("refresh lost")
		}
		if err := d.Forget(ctx, key, old); err != nil || getOne(t, d, key) != fresh {
			t.Fatal("late miss invalidated new publication", err)
		}
		old = fresh
	}
	if err := d.Forget(ctx, key, old); err != nil {
		t.Fatal(err)
	}
	if err := d.Forget(ctx, digest("absent"), old); err != nil {
		t.Fatal(err)
	}
	s, first, err := d.Begin(ctx, []string{key, key})
	if err != nil || len(first[key]) != 0 || len(first) != 1 {
		t.Fatal(first, err)
	}
	s.Close()
}

func TestPagedAndIsolated(t *testing.T) {
	d := private(t)
	ctx := t.Context()
	key := digest("object")
	other := digest("other")
	names := make(map[string]bool)
	const copies = 1025
	for i := range copies {
		name := fmt.Sprintf("gust-%d", i)
		names[name] = true
		if err := d.Record(ctx, key, name); err != nil {
			t.Fatal(err)
		}
	}
	path, _ := d.folder(key)
	for _, row := range []struct{ name, text string }{
		{".unfinished", ""},
		{digest("bogus"), strings.Repeat("a", 4097)},
		{digest("short"), "invalid"},
		{digest("misplaced"), digest("version") + "\ngust-2"},
	} {
		if err := os.WriteFile(filepath.Join(path, row.name), []byte(row.text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(path, digest("gust-2")), filepath.Join(path, digest("link"))); err != nil {
		t.Fatal(err)
	}
	s, first, err := d.Begin(ctx, []string{key, other})
	if err != nil || len(first[key]) != PageSize || len(first[other]) != 0 {
		t.Fatal(err)
	}
	defer s.Close()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.More(cancelled, key); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for page := first[key]; len(page) > 0; {
		if len(page) > PageSize {
			t.Fatal("oversized page")
		}
		for _, item := range page {
			if !names[item.Name] || !item.Valid() {
				t.Fatal("invalid or duplicate", item)
			}
			delete(names, item.Name)
		}
		page, err = s.More(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(names) != 0 || len(s.open) != 0 {
		t.Fatal("missing locations or leaked cursors")
	}
	second, err := Open(digest("different transport"))
	if err != nil {
		t.Fatal(err)
	}
	otherScan, rows, err := second.Begin(ctx, []string{key})
	if err != nil || len(rows[key]) != 0 {
		t.Fatal("wrong route", rows, err)
	}
	otherScan.Close()
	if _, err := os.Stat(second.path); !os.IsNotExist(err) {
		t.Fatal("directory created on miss")
	}
}

func TestBoundaries(t *testing.T) {
	d := private(t)
	ctx := t.Context()
	key := digest("key")
	if _, err := Open(".."); err == nil {
		t.Fatal("invalid scope")
	}
	for _, keys := range [][]string{nil, {"../dir"}, make([]string, MaxKeys+1)} {
		if s, _, err := d.Begin(ctx, keys); err == nil || s != nil {
			t.Fatal("invalid batch accepted")
		}
	}
	if d.Record(ctx, key, "a\nb") == nil || d.Record(ctx, "../key", "a") == nil || d.Forget(ctx, key, Location{}) == nil {
		t.Fatal("bad publication accepted")
	}
	file, _ := d.folder(key)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if d.Record(ctx, key, "one") == nil {
		t.Fatal("wrote through regular file")
	}
	if _, _, err := d.Begin(ctx, []string{key}); err == nil {
		t.Fatal("read a regular file as directory")
	}
	if err := d.Forget(ctx, key, Location{"one", digest("1")}); err == nil {
		t.Fatal("not a directory")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := d.Record(ctx, key, "one"); err != nil {
		t.Fatal(err)
	}
	f, err := openFolder(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	if err := d.Record(wait, key, "other"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := d.Record(wait, key, "other"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	s, _, err := d.Begin(ctx, []string{key})
	if err != nil {
		t.Fatal(err)
	}
	bad, err := openFolder(file)
	if err != nil {
		t.Fatal(err)
	}
	s.open[key] = bad
	bad.Close()
	if _, err := s.More(ctx, key); err == nil {
		t.Fatal("failed read lost error")
	}
	s.Close()
}

func TestSimultaneousHolders(t *testing.T) {
	d := private(t)
	key := digest("same action")
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if err := d.Record(t.Context(), key, fmt.Sprint(i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s, first, err := d.Begin(t.Context(), []string{key})
	if err != nil || len(first[key]) != 12 {
		t.Fatal(first, err)
	}
	s.Close()
}
