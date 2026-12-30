package upgrade

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func put(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func installed(t *testing.T) target {
	t.Helper()
	name := filepath.Join(t.TempDir(), "gust")
	put(t, name, []byte("working binary"), 0751)
	if err := os.Chmod(name, 0751); err != nil {
		t.Fatal(err)
	}
	dst, err := inspect(name)
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func checkFile(t *testing.T, dst target, expected string) {
	t.Helper()
	data, err := os.ReadFile(dst.path)
	if err != nil || string(data) != expected {
		t.Fatalf("unexpected installed bytes %q (%v)", data, err)
	}
	files, err := os.ReadDir(filepath.Dir(dst.path))
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected staging files %v (%v)", files, err)
	}
}

func TestAtomicReplacement(t *testing.T) {
	dst := installed(t)
	alias := filepath.Join(t.TempDir(), "gust")
	if err := os.Symlink(dst.path, alias); err != nil {
		t.Fatal(err)
	}
	resolved, err := inspect(alias)
	if err != nil || resolved.path != dst.path {
		t.Fatalf("wrong target %v, %v", resolved, err)
	}
	old, err := os.Open(dst.path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := resolved.replace(t.Context(), []byte("new binary")); err != nil {
		t.Fatal(err)
	}
	checkFile(t, dst, "new binary")
	if link, err := os.Readlink(alias); err != nil || link != dst.path {
		t.Fatal("replaced symlink")
	}
	if st, err := os.Stat(alias); err != nil || st.Mode() != dst.original.Mode() || os.SameFile(st, dst.original) {
		t.Fatal("replacement must preserve permissions and change inode")
	}
	if data, err := io.ReadAll(old); err != nil || string(data) != "working binary" {
		t.Fatal("old descriptor was changed")
	}
	if err := dst.replace(t.Context(), []byte("stale")); !errors.Is(err, errChanged) {
		t.Fatal("stale process replaced newer installation", err)
	}
	checkFile(t, dst, "new binary")
}

func TestInstallFailuresKeepWorkingBinary(t *testing.T) {
	for _, scenario := range []string{"cancelled", "busy", "empty", "modified", "chmod", "retargeted"} {
		t.Run(scenario, func(t *testing.T) {
			dst := installed(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			data := []byte("replacement")
			want := "working binary"
			switch scenario {
			case "cancelled":
				cancel()
			case "busy":
				lock, err := os.Open(dst.path)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
					t.Fatal(err)
				}
			case "empty":
				data = nil
			case "modified":
				want = "new contents from another installer"
				put(t, dst.path, []byte(want), 0751)
			case "chmod":
				if err := os.Chmod(dst.path, 0700); err != nil {
					t.Fatal(err)
				}
			case "retargeted":
				other := filepath.Join(t.TempDir(), "other")
				if err := os.Rename(dst.path, other); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, dst.path); err != nil {
					t.Fatal(err)
				}
			}
			if err := dst.replace(ctx, data); err == nil {
				t.Fatal("unexpected replacement")
			}
			checkFile(t, dst, want)
		})
	}
}

func TestExecutableChecks(t *testing.T) {
	if _, err := executable(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "data")
	put(t, path, []byte("data"), 0600)
	for _, p := range []string{dir, path, filepath.Join(dir, "missing")} {
		if _, err := inspect(p); err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
}
