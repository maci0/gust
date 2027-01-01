package store

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func checkCaptureTemps(t *testing.T, s *Store) {
	t.Helper()
	if err := filepath.WalkDir(s.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(entry.Name(), ".gust-") {
			t.Errorf("leaked temporary file %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureFilteredOutputs(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	var want []File
	for _, name := range []string{"app", "ignored", "sub/app.o", "symbols"} {
		data := bytes.Repeat([]byte(name), 16385)
		if name == "symbols" {
			data = nil
		}
		f := File{Path: name, Hash: Sum(data), Size: int64(len(data)), Exec: name == "app"}
		if err := os.WriteFile(filepath.Join(dir, name), data, f.Mode()); err != nil {
			t.Fatal(err)
		}
		if name != "ignored" {
			want = append(want, f)
		}
	}
	// An existing blob with the right length still needs replacing.
	if err := s.Put(want[0], bytes.NewReader(bytes.Repeat([]byte("app"), 16385))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Blob(want[0].Hash), make([]byte, want[0].Size), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := s.CaptureFiltered(dir, func(rel string) bool { return rel == "ignored" })
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if u, err := s.Usage(); err != nil || u.Blobs != len(want) {
		t.Fatal(u, err)
	}
	for _, f := range want {
		if blob, err := Describe(s.Blob(f.Hash), f.Path); err != nil || blob.Hash != f.Hash || blob.Size != f.Size {
			t.Fatal(blob, err)
		}
		if info, err := os.Lstat(s.Blob(f.Hash)); err != nil || info.Mode() != 0600 {
			t.Fatal(info, err)
		}
	}
	checkCaptureTemps(t, s)
}

func TestCaptureCompare(t *testing.T) {
	var buf captureBuffer
	for _, n := range []int{0, 1, 16383, 16384, 16385, 65537} {
		data := bytes.Repeat([]byte{42}, n)
		compare := func(staged, source []byte) (string, error) {
			return buf.compare(bytes.NewReader(staged), bytes.NewReader(source), int64(n))
		}
		if hash, err := compare(data, data); err != nil || hash != Sum(data) {
			t.Fatal(n, hash, err)
		}
		bad := [][]byte{append(bytes.Clone(data), 1)}
		if n != 0 {
			torn := bytes.Clone(data)
			torn[n/2]++
			bad = append(bad, data[:n-1], torn)
		}
		for _, other := range bad {
			if _, err := compare(other, data); err == nil {
				t.Fatalf("accepted damaged snapshot of %d bytes", n)
			}
			if _, err := compare(data, other); err == nil {
				t.Fatalf("accepted changed source of %d bytes", n)
			}
		}
	}
}

func TestCaptureCopyErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{2, 4, 5} {
		in, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.CreateTemp(dir, "stage-*")
		if err != nil {
			t.Fatal(err)
		}
		if size == 4 {
			out.Close()
		}
		_, err = captureDigest(out, in, size, 1)
		if err == nil || (size == 4 && !errors.Is(err, os.ErrClosed)) {
			t.Fatal(size, err)
		}
		if n, err := in.Seek(0, io.SeekCurrent); err != nil || n > size+1 {
			t.Fatal("unbounded read", n, err)
		}
		in.Close()
		out.Close()
	}
}

func TestCaptureSparseOutput(t *testing.T) {
	const size = 1 << 20
	if preferClone(size-1, 2048) || !preferClone(size, 2048) ||
		preferClone(size+1, 2048) || !preferClone(size+1, 2049) {
		t.Fatal("wrong size or partial block boundary")
	}
	s := newStore(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "app")
	if err := os.WriteFile(path, []byte("header"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size+1); err != nil {
		t.Fatal(err)
	}
	files, err := s.Capture(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	want := make([]byte, size+1)
	copy(want, "header")
	if got, err := os.ReadFile(s.Blob(files[0].Hash)); err != nil || !bytes.Equal(got, want) || files[0].Hash != Sum(want) {
		t.Fatal("sparse output lost bytes", err)
	}
}

func TestCaptureSourceReplaced(t *testing.T) {
	for _, change := range []string{"deleted", "mode", "replaced", "symlink"} {
		t.Run(change, func(t *testing.T) {
			s := newStore(t)
			dir := t.TempDir()
			source, staged := filepath.Join(dir, "app"), filepath.Join(dir, "staged")
			data := []byte("original")
			f := File{Path: "app", Hash: Sum(data), Size: int64(len(data))}
			for _, path := range []string{source, staged} {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "deleted":
				err = os.Remove(source)
			case "mode":
				err = os.Chmod(source, 0700)
			case "replaced":
				if err = os.WriteFile(source+".new", []byte("REPLACED"), 0600); err == nil {
					err = os.Chtimes(source+".new", before.ModTime(), before.ModTime())
				}
				if err == nil {
					err = os.Rename(source+".new", source)
				}
			case "symlink":
				if err = os.Remove(source); err == nil {
					err = os.Symlink(staged, source)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.publishCapture(f, staged, source, StampOf(before)); !errors.Is(err, ErrContent) || s.Has(f) {
				t.Fatal("published changed source", err)
			}
		})
	}
}

func TestCaptureInvalidOutputs(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out")
	if err := os.WriteFile(path, []byte("result"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.captureFile(path, "out", 5); err == nil {
		t.Fatal("ignored remaining byte limit")
	}
	for _, bad := range []string{"..", "bad\\name", "a//b"} {
		if _, err := s.captureFile(path, bad, MaxBytes); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := s.CaptureFiltered(dir, func(string) bool {
		if err := os.Rename(path, path+".other"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path+".other", path); err != nil {
			t.Fatal(err)
		}
		return false
	}); err == nil {
		t.Fatal("followed a symlink substituted during the walk")
	}
	if _, err := s.Capture(dir); err == nil {
		t.Fatal("accepted symlink")
	}
	if u, err := s.Usage(); err != nil || u != (Usage{}) {
		t.Fatal("published invalid output", u, err)
	}
	checkCaptureTemps(t, s)
}

func TestCapturePublicationFailures(t *testing.T) {
	dir := t.TempDir()
	data := []byte("result")
	if err := os.WriteFile(filepath.Join(dir, "out"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{"temp", "shard", "blob", "missing shard"} {
		t.Run(where, func(t *testing.T) {
			s := newStore(t)
			blobs := filepath.Join(s.Dir, "blobs")
			temp := filepath.Join(blobs, "00")
			var err error
			switch where {
			case "temp":
				err = os.WriteFile(temp, nil, 0600)
			case "shard", "missing shard":
				if os.Geteuid() == 0 {
					t.Skip("directory permissions require an unprivileged user")
				}
				if where == "shard" {
					err = os.Mkdir(temp, 0700)
				}
				if err == nil {
					err = os.Chmod(blobs, 0500)
				}
				defer os.Chmod(blobs, 0700)
			case "blob":
				err = os.MkdirAll(s.Blob(Sum(data)), 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if files, err := s.Capture(dir); err == nil || files != nil {
				t.Fatal("published despite failure", files, err)
			}
			checkCaptureTemps(t, s)
		})
	}
}

func TestCaptureAcrossMounts(t *testing.T) {
	s := newStore(t)
	dir, err := os.MkdirTemp("/dev/shm", "capture-*")
	if err != nil {
		t.Skip("no shared memory mount", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "stage")
	f := File{Path: "app", Hash: Sum([]byte("good")), Size: 4}
	source := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(source, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || StampOf(st).Dev == StampOf(info).Dev {
		t.Skip("need two mounts")
	}
	for _, content := range []string{"torn", "good"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		err := s.publishCapture(f, path, source, StampOf(info))
		if content == "torn" {
			if !errors.Is(err, ErrContent) || s.Has(f) {
				t.Fatal("published damaged bytes", err)
			}
		} else if err != nil || !s.Has(f) {
			t.Fatal("failed to restage", err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("left cross-device staging file", err)
	}
	checkCaptureTemps(t, s)
}

func TestConcurrentCapture(t *testing.T) {
	// Repeat with a reflink-capable directory when available.
	for _, mount := range []string{"", os.Getenv("GUST_TEST_CLONE_DIR")} {
		root, err := os.MkdirTemp(mount, "capture-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		s, err := Open(filepath.Join(root, "cache"))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "outputs")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		data := bytes.Repeat([]byte("abcd"), 1<<18+1)
		want := File{Path: "app", Hash: Sum(data), Size: int64(len(data))}
		path := filepath.Join(dir, want.Path)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				got, err := s.Capture(dir)
				if err != nil || len(got) != 1 || got[0] != want {
					t.Error(got, err)
				}
				if blob, err := os.ReadFile(s.Blob(want.Hash)); err != nil || !bytes.Equal(blob, data) {
					t.Error("partial blob", err)
				}
			})
		}
		wg.Wait()
		if err := os.WriteFile(path, []byte("recompiled"), 0600); err != nil {
			t.Fatal(err)
		}
		if blob, err := os.ReadFile(s.Blob(want.Hash)); err != nil || !bytes.Equal(blob, data) {
			t.Fatal("compiler output and cache share writes", err)
		}
		checkCaptureTemps(t, s)
	}
}
