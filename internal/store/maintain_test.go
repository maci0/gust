package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPruneUsage(t *testing.T) {
	s := newStore(t)
	save(t, s, "one", 72*time.Hour, "shared", strings.Repeat("a", 3000))
	save(t, s, "two", 48*time.Hour, "shared", strings.Repeat("b", 3000))
	save(t, s, "three", 24*time.Hour, "shared", strings.Repeat("c", 3000))
	now := time.Now()
	usage := func() Usage {
		u, err := s.Usage()
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	if _, _, err := s.PruneUsage(-1, now, false); err == nil {
		t.Fatal("accepted negative target")
	}
	for _, tc := range []struct {
		limit int64
		left  int
	}{{40000, 3}, {8000, 2}, {700, 0}, {0, 0}} {
		before := usage()
		preview, planned, err := s.PruneUsage(tc.limit, now, true)
		if err != nil || preview != before || usage() != before {
			t.Fatalf("preview=%+v before=%+v: %v", preview, before, err)
		}
		after, freed, err := s.PruneUsage(tc.limit, now, false)
		if err != nil || after != usage() || after.Actions != tc.left || planned != freed || before.Bytes-after.Bytes != freed {
			t.Fatalf("preview=%+v after=%+v freed=%d want=%d: %v", preview, after, freed, planned, err)
		}
	}
}

func TestMaintenanceRejectsLinkedDataRoots(t *testing.T) {
	for _, kind := range []string{"actions", "blobs"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			key := save(t, s, "safe", 24*time.Hour, "stay")
			var damaged []string
			for _, sub := range []string{"actions", "blobs"} {
				file := filepath.Join(s.Dir, sub, "aa", strings.Repeat("a", 64))
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
				damaged = append(damaged, file)
			}
			path := filepath.Join(s.Dir, kind)
			other := filepath.Join(t.TempDir(), kind)
			if err := os.Rename(path, other); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, path); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Usage(); err == nil {
				t.Fatal("inspected linked directory")
			}
			if _, err := s.Prune(0, time.Now(), false); err == nil || !has(s, key) {
				t.Fatalf("unsafe prune: %v", err)
			}
			if _, err := s.Verify(); err == nil {
				t.Fatal("verified through linked data root")
			}
			for _, dry := range []bool{true, false} {
				if _, err := s.Clear(dry); err == nil {
					t.Fatal("cleared through linked data root")
				}
			}
			for _, file := range damaged {
				if b, err := os.ReadFile(file); err != nil || string(b) != "unrelated" {
					t.Fatal("touched unrelated file", err)
				}
			}
		})
	}
}

func TestPruneUsageTempAndGrace(t *testing.T) {
	s := newStore(t)
	key := save(t, s, "fresh", 0, "new")
	path := filepath.Join(s.Dir, "actions", key[:2], ".gust-temp")
	if err := os.WriteFile(path, []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if u, _, err := s.PruneUsage(0, time.Now(), false); err != nil || u != (Usage{Blobs: 1, Bytes: 10}) {
		t.Fatal(u, err)
	}
	if u, n, err := s.PruneUsage(0, time.Now().Add(2*Grace), false); err != nil || u != (Usage{}) || n != 10 {
		t.Fatal(u, n, err)
	}
}

func TestPruneUsageMissingDirectory(t *testing.T) {
	s := newStore(t)
	if err := os.Remove(filepath.Join(s.Dir, "blobs")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.PruneUsage(0, time.Now(), false); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestDataRootChangedBeforeOpen(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{t.TempDir(), filepath.Join(dir, "missing")} {
		if root, err := openSameDirectory(path, info); err == nil {
			root.Close()
			t.Fatal("opened a different directory")
		}
	}
}

func TestPruneRaceAfterScan(t *testing.T) {
	records, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer records.Close()
	var p prune
	var damaged int
	for _, e := range []entry{{path: "gone"}, {name: ".gust-work"}} {
		if err := verifyEntry(records, records, e, &damaged); err != nil || damaged != 0 {
			t.Fatal(damaged, err)
		}
	}
	if err := verifyEntry(records, records, entry{path: "../elsewhere"}, &damaged); err == nil {
		t.Fatal("escaped the opened root")
	}
	// A record that disappeared must never count as ours to reclaim.
	for _, limit := range []int64{0, 100} {
		if _, err := p.retain(records, []entry{{path: "gone", size: 1}}, limit); err != nil || p.freed != 0 {
			t.Fatal(p, err)
		}
	}
	if err := records.Mkdir("changed", 0700); err != nil {
		t.Fatal(err)
	}
	if err := records.WriteFile("changed/unmanaged", []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path  string
		limit int64
	}{
		{"changed", 0}, {"changed", 100}, {"../outside", 100},
	} {
		if _, err := p.retain(records, []entry{{path: tc.path, size: 1}}, tc.limit); err == nil || p.freed != 0 {
			t.Fatalf("unsafe eviction: %v %v", tc, p)
		}
	}
}

func TestPruneUnreadableShard(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a mode-000 directory")
	}
	s := newStore(t)
	path := filepath.Join(s.Dir, "actions", "aa")
	if err := os.Mkdir(path, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0700) })
	if _, err := s.Usage(); err == nil {
		t.Fatal("accepted incomplete inventory")
	}
	if _, _, err := s.PruneUsage(0, time.Now(), false); err == nil {
		t.Fatal("pruned with incomplete action set")
	}
	if _, err := s.Clear(false); err == nil {
		t.Fatal("cleared unreadable shard")
	}
	if _, err := s.Verify(); err == nil {
		t.Fatal("verified unreadable shard")
	}
}

func TestPruneRejectsUnmanagedFiles(t *testing.T) {
	s := newStore(t)
	other := newStore(t)
	key := save(t, other, "unrelated", 48*time.Hour, "safe")
	if err := os.Symlink(filepath.Join(other.Dir, "actions", key[:2]), filepath.Join(s.Dir, "actions", key[:2])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "blobs", "unmanaged"), []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.Dir, "blobs", "xy"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "blobs", "xy", ".gust-other"), []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if u, n, err := s.PruneUsage(0, time.Now(), false); err != nil || n != 0 || u != (Usage{}) || !has(other, key) {
		t.Fatal(u, n, err)
	}
}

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
	if _, err := s.Prune(1<<40, time.Now(), false); err != nil || !has(s, old) || !has(s, middle) || !has(s, recent) {
		t.Fatal("removed entries below the limit", err)
	}
	if _, err := s.Prune(22_000, time.Now(), false); err != nil {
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
	if _, err := s.Prune(0, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); err != nil || !s.Has(f) {
		t.Fatal("removed output of a running build")
	}
	if _, err := os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatal("kept an abandoned write")
	}
	if _, err := s.Prune(0, time.Now().Add(2*Grace), false); err != nil || s.Has(f) {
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
	if _, err := s.Clear(false); err != nil {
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
	if _, err := s.Prune(6000, time.Now(), false); err != nil || !has(s, used) || has(s, idle) {
		t.Fatal("pruning ignored recent use", err)
	}
}

func TestDryRunMatchesTheRealThing(t *testing.T) {
	s := newStore(t)
	for i := range 5 {
		save(t, s, string(rune('a'+i)), time.Duration(i+2)*24*time.Hour, "shared", strings.Repeat(string(rune('a'+i)), 4000))
	}
	before, err := s.Usage()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, run := range []func(bool) (int64, error){
		func(dry bool) (int64, error) { return s.Prune(9000, now, dry) },
		s.Clear,
	} {
		planned, err := run(true)
		if err != nil || planned == 0 {
			t.Fatal(planned, err)
		}
		if u, err := s.Usage(); err != nil || u != before {
			t.Fatalf("a dry run changed the cache: %+v %v", u, err)
		}
		freed, err := run(false)
		after, usageErr := s.Usage()
		if err != nil || usageErr != nil || freed != planned || before.Bytes-after.Bytes != freed {
			t.Fatalf("planned %d, freed %d, %+v %v %v", planned, freed, after, err, usageErr)
		}
		before = after
	}
}
