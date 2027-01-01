package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"testing/iotest"
)

// A file can disappear after directory enumeration, or fail partway
// through a read. Neither case can produce a trusted digest.
type disappeared struct{ fs.DirEntry }

func (disappeared) Info() (fs.FileInfo, error) { return nil, fs.ErrNotExist }

type failedRead struct{ fs.File }

func (failedRead) Read([]byte) (int, error) { return 0, syscall.EIO }

type interruptedTree struct {
	fs.FS
	disappear bool
}

func (tree interruptedTree) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(tree.FS, name)
	if tree.disappear {
		entries[0] = disappeared{entries[0]}
	}
	return entries, err
}
func (tree interruptedTree) Open(name string) (fs.File, error) {
	f, err := tree.FS.Open(name)
	if name == "file" && err == nil {
		return failedRead{f}, nil
	}
	return f, err
}

func TestSnapshotReadFailures(t *testing.T) {
	files := fstest.MapFS{"file": {Data: []byte("content")}}
	for _, tc := range []struct {
		gone bool
		want error
	}{{true, fs.ErrNotExist}, {false, syscall.EIO}} {
		_, err := snapshotFS(interruptedTree{files, tc.gone}, "", "")
		if !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
	// Enumeration reports a link but the filesystem cannot read it.
	links := fstest.MapFS{"link": {Mode: fs.ModeSymlink, Data: []byte("target")}}
	if _, err := snapshotFS(interruptedTree{links, false}, "", ""); err == nil {
		t.Fatal("unreadable link accepted")
	}
}

func TestDigestParity(t *testing.T) {
	data := bytes.Repeat([]byte("fragment"), 8192)
	for _, prefix := range [][]byte{nil, []byte("header")} {
		got, err := streamDigest(prefix, iotest.HalfReader(bytes.NewReader(data)))
		want := sha256.Sum256(bytes.Join([][]byte{prefix, data}, nil))
		if err != nil || got != want {
			t.Fatalf("got %x, %v, want %x", got, err, want)
		}
	}
}

func TestSnapshot(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{dir, filepath.Join(dir, "missing")} {
		if _, err := outputs(p, ""); err == nil {
			t.Fatal("accepted empty or missing directory")
		}
	}
	file := filepath.Join(dir, "bin", "a")
	put(t, file, "one")
	if os.Geteuid() != 0 {
		if err := os.Chmod(file, 0000); err != nil {
			t.Fatal(err)
		}
		if _, err := outputs(dir, ""); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected unreadable output, got %v", err)
		}
		if err := os.Chmod(file, 0700); err != nil {
			t.Fatal(err)
		}
	}
	sym := filepath.Join(dir, "link")
	if err := os.Symlink("bin/a", sym); err != nil {
		t.Fatal(err)
	}
	read := func() snapshot {
		x, err := outputs(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	ref := read()
	if err := ref.compare(read(), nil, false); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(){
		func() { put(t, file, "two") },
		func() {
			put(t, file, "one")
			if err := os.Chmod(file, 0600); err != nil {
				t.Fatal(err)
			}
		},
		func() {
			if err := os.Chmod(file, 0700); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "extra"), "extra")
		},
		func() {
			if err := os.Remove(sym); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("other", sym); err != nil {
				t.Fatal(err)
			}
		},
	} {
		mutate()
		if err := ref.compare(read(), nil, false); err == nil {
			t.Fatal("accepted changed snapshot")
		}
	}
	if _, err := outputs(dir, "lib.so"); err == nil {
		t.Fatal("accepted malformed ELF")
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := outputs(dir, ""); err == nil {
		t.Fatal("accepted special file")
	}
}

// Hand the checker a real ELF and mutate only its RUNPATH. Do not run it.
func TestRunpathNeedsPlainWitnessAndSameLibrary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux ELF")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("cc unavailable")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "zig-out")
	file := filepath.Join(dir, "bin", "a")
	lib := "libsurvey.so"
	a, b := ".zig-cache/o/"+strings.Repeat("1", 32), ".zig-cache/o/"+strings.Repeat("2", 32)
	put(t, file, "")
	put(t, filepath.Join(root, a, "lib.c"), "int value(void){return 42;}\n")
	put(t, filepath.Join(root, "main.c"), "extern int value(void); int main(void){return value();}\n")
	compile := func(args ...string) {
		cmd := exec.CommandContext(t.Context(), "cc", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("cc: %v %s", err, out)
		}
	}
	compile("-shared", "-fPIC", "-o", filepath.Join(a, lib), filepath.Join(a, "lib.c"))
	compile("main.c", "-L"+a, "-Wl,--enable-new-dtags,-rpath,"+a, "-lsurvey", "-o", file)
	if _, err := linkedDigest(file, filepath.Join(root, "no-files"), lib); err == nil {
		t.Fatal("accepted missing build directory")
	}
	if _, err := linkedDigest("absent", root, lib); err == nil {
		t.Fatal("accepted missing file")
	}
	if _, err := linkedDigest(file, root, "other.so"); err == nil {
		t.Fatal("accepted missing dependency")
	}
	read := func() snapshot {
		x, err := outputs(dir, lib)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	ref := read()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write := func(text string) { put(t, file, string(bytes.Replace(data, []byte(a), []byte(text), 1))) }
	write(strings.Repeat("x", len(a)))
	if _, err := outputs(dir, lib); err == nil {
		t.Fatal("accepted invalid path")
	}
	write(b)
	if _, err := outputs(dir, lib); err == nil {
		t.Fatal("accepted missing library")
	}
	outside := filepath.Join(t.TempDir(), "outside")
	put(t, outside, "must stay outside")
	if err := os.MkdirAll(filepath.Join(root, b), 0700); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{outside, filepath.Join("..", "..", "..", "..", filepath.Base(filepath.Dir(outside)), "outside"), lib} {
		link := filepath.Join(root, b, lib)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, err := outputs(dir, lib); err == nil {
			t.Fatal("accepted invalid library link", target)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	content, err := os.ReadFile(filepath.Join(root, a, lib))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, b, lib), string(content))
	if os.Geteuid() != 0 {
		path := filepath.Join(root, b, lib)
		if err := os.Chmod(path, 0000); err != nil {
			t.Fatal(err)
		}
		if _, err := outputs(dir, lib); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected unreadable library, got %v", err)
		}
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	got := read()
	allowed := map[string]bool{}
	if ref.compare(got, allowed, false) == nil {
		t.Fatal("accepted unwitnessed path difference")
	}
	if err := ref.compare(got, allowed, true); err != nil {
		t.Fatal(err)
	}
	if err := ref.compare(got, allowed, false); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, b, lib), "wrong library")
	if ref.compare(read(), allowed, false) == nil {
		t.Fatal("accepted mismatched library")
	}
	put(t, file, string(data)+"extra")
	if ref.compare(read(), allowed, false) == nil {
		t.Fatal("accepted extra bytes")
	}
	put(t, file, string(data)+a)
	if _, err := outputs(dir, lib); err == nil {
		t.Fatal("accepted ambiguous path")
	}
}
