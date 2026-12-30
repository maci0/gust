package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// save records one action with the given outputs, last used age ago.
func save(t *testing.T, s *Store, name string, age time.Duration, contents ...string) string {
	t.Helper()
	key := Sum([]byte(name))
	when := time.Now().Add(-age)
	var files []File
	for i, text := range contents {
		f := File{Path: string(rune('a' + i)), Hash: Sum([]byte(text)), Size: int64(len(text))}
		if err := s.Put(f, strings.NewReader(text)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(s.Blob(f.Hash), when, when); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if err := s.Save(key, Result{Reply: []byte(name), Files: files}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(s.Dir, "actions", key[:2], key), when, when); err != nil {
		t.Fatal(err)
	}
	return key
}

func has(s *Store, key string) bool { _, ok := s.Lookup(key); return ok }

func TestPruneKeepsRecentActionsAndSharedOutputs(t *testing.T) {
	s := newStore(t)
	big := strings.Repeat("x", 10_000)
	old := save(t, s, "old", 72*time.Hour, "shared", big+"old")
	middle := save(t, s, "middle", 48*time.Hour, "shared", big+"middle")
	recent := save(t, s, "recent", 24*time.Hour, "shared", big+"recent")
	if err := s.Prune(1<<40, time.Now()); err != nil || !has(s, old) || !has(s, middle) || !has(s, recent) {
		t.Fatal("removed entries below the limit", err)
	}
	if err := s.Prune(22_000, time.Now()); err != nil {
		t.Fatal(err)
	}
	if has(s, old) || !has(s, middle) || !has(s, recent) {
		t.Fatal("did not remove exactly the oldest action")
	}
	if _, err := os.Stat(s.Blob(Sum([]byte(big + "old")))); !os.IsNotExist(err) {
		t.Fatal("kept an unreferenced blob")
	}
	u, err := s.Usage()
	if err != nil || u.Actions != 2 || u.Blobs != 3 || u.Bytes > 22_000 {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestPruneLeavesRunningBuildsAlone(t *testing.T) {
	s := newStore(t)
	f := File{Path: "pending", Hash: Sum([]byte("pending")), Size: 7}
	if err := s.Put(f, strings.NewReader("pending")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(s.Blob(f.Hash))
	fresh, abandoned := filepath.Join(dir, ".gust-1"), filepath.Join(dir, ".gust-2")
	for _, path := range []string{fresh, abandoned} {
		if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * Grace)
	if err := os.Chtimes(abandoned, past, past); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); err != nil || !s.Has(f) {
		t.Fatal("removed output of a running build")
	}
	if _, err := os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatal("kept an abandoned write")
	}
	if err := s.Prune(0, time.Now().Add(2*Grace)); err != nil || s.Has(f) {
		t.Fatal("kept an abandoned blob", err)
	}
}

func TestVerifyAndClear(t *testing.T) {
	s := newStore(t)
	good := save(t, s, "good", 0, "good output")
	blob := save(t, s, "blob", 0, "damaged one")
	record := save(t, s, "record", 0, "another one")
	// Keep the size, so only hashing the content can find the damage.
	if err := os.WriteFile(s.Blob(Sum([]byte("damaged one"))), []byte("DAMAGED one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "actions", record[:2], record), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	// One blob, the action that needs it, and one record.
	if n, err := s.Verify(); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if !has(s, good) || has(s, blob) || has(s, record) {
		t.Fatal("unexpected entries after verification")
	}
	if n, err := s.Verify(); err != nil || n != 0 {
		t.Fatal("damage remains", n, err)
	}

	outside := filepath.Join(t.TempDir(), "outside")
	unrelated := filepath.Join(s.Dir, "blobs", "notes.txt")
	odd := filepath.Join(s.Dir, "blobs", good[:2], "notes.txt")
	for _, path := range []string{outside, unrelated, odd} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("mine"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(s.Dir, "blobs", "ff", strings.Repeat("f", 64))
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if u, err := s.Usage(); err != nil || u != (Usage{}) {
		t.Fatalf("%+v %v", u, err)
	}
	for _, path := range []string{outside, unrelated, odd} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("removed an unrelated file", err)
		}
	}
}

func TestTouchProtectsUsedActions(t *testing.T) {
	s := newStore(t)
	used := save(t, s, "used", 72*time.Hour, strings.Repeat("u", 5000))
	idle := save(t, s, "idle", 48*time.Hour, strings.Repeat("i", 5000))
	s.Touch(used)
	if err := s.Prune(6000, time.Now()); err != nil || !has(s, used) || has(s, idle) {
		t.Fatal("pruning ignored recent use", err)
	}
}
