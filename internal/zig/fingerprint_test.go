package zig

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFingerprintBoundary(t *testing.T) {
	root := scratch(t)
	cache := scratch(t)
	tool := Tool{Exe: filepath.Join(root, "zig"), Lib: filepath.Join(root, "lib")}
	put(t, root, "zig", "compiler")
	put(t, root, "lib/std/std.zig", "before")
	put(t, root, "lib/libc/inc.h", "unused")
	fingerprint := func() string {
		got, err := tool.Fingerprint(cache)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := fingerprint()
	put(t, root, "lib/libc/inc.h", "changed")
	if fingerprint() != first {
		t.Fatal("excluded C runtime changed a pure Zig action")
	}
	for _, bad := range []string{"libc/inc.h", "libcxx/include/x", "../outside", "libtsan/a", "/tmp/x", "libunwind/dir", "libcxxabi/x"} {
		if (Action{}).CheckInputs(Report{Inputs: []string{"\x02" + bad}}, root, cache) == nil {
			t.Fatalf("accepted unverified input %q", bad)
		}
	}
	st, err := os.Stat(filepath.Join(root, "lib/std/std.zig"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "lib/std/std.zig", "after!")
	if err := os.Chtimes(filepath.Join(root, "lib/std/std.zig"), st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	second := fingerprint()
	if second == first {
		t.Fatal("same-size edit with restored mtime went unnoticed")
	}
	put(t, root, "zig", "another compiler")
	if fingerprint() == second {
		t.Fatal("compiler edit went unnoticed")
	}
}

// The order is part of every action key, so it must match a plain walk.
func TestLibraryOrder(t *testing.T) {
	lib := scratch(t)
	for _, name := range []string{"a/b/c.zig", "a.zig", "a-b/x", "a/b.zig", "a/B", "z", "std/std.zig", "std/a b/c", "std.zig", "A/z", "libc/skipped", "std/libc/kept", "é/x"} {
		put(t, lib, name, name)
	}
	checkLibraryOrder(t, lib)
	if err := os.Symlink("z", filepath.Join(lib, "std", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := libraryFiles(lib, false); err == nil {
		t.Fatal("accepted a symlink in the library")
	}
	if _, err := libraryFiles(filepath.Join(lib, "missing"), false); err == nil {
		t.Fatal("accepted a missing library")
	}
	if name := os.Getenv("GUST_TEST_ZIG"); name != "" {
		exe, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			t.Fatal(err)
		}
		checkLibraryOrder(t, filepath.Join(filepath.Dir(exe), "lib"))
	}
}

func checkLibraryOrder(t *testing.T, lib string) {
	root := scratch(t)
	put(t, root, "zig", "compiler")
	tool := Tool{Exe: filepath.Join(root, "zig"), Lib: lib}
	var want []string
	err := filepath.WalkDir(lib, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if filepath.Dir(path) == lib && !inToolchain(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(lib, path)
		want = append(want, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		var got []string
		err := tool.WalkToolchain(func(name, filename string, info fs.FileInfo) error {
			if name == "zig" && filename == tool.Exe && got == nil {
				return nil
			}
			rel := strings.TrimPrefix(name, "lib/")
			if filename != filepath.Join(lib, rel) || info.Name() != path.Base(name) {
				t.Fatalf("unexpected entry %s: %s %s", name, filename, info.Name())
			}
			got = append(got, rel)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("order differs from a plain walk:\n%q\n%q", got, want)
		}
	}
	stop := errors.New("stop")
	for _, entry := range []string{"zig", "lib/" + want[0]} {
		if err := tool.WalkToolchain(func(name, _ string, _ fs.FileInfo) error {
			if name == entry {
				return stop
			}
			return nil
		}); err != stop {
			t.Fatalf("walk did not stop at %s: %v", entry, err)
		}
	}
}
