package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setupCObject(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" || os.Getenv("GUST_TEST_ZIG") == "" {
		t.Skip("set GUST_TEST_ZIG to test real C object hits")
	}
	zig, err := exec.LookPath(os.Getenv("GUST_TEST_ZIG"))
	if err != nil {
		t.Fatal(err)
	}
	zig, err = filepath.Abs(zig)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_CACHE_DIR", t.TempDir())
	for _, key := range []string{"ZIG_LIBC", "CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "NIX_CFLAGS_COMPILE", "NIX_CFLAGS_LINK", "NIX_LDFLAGS"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir())
	return zig
}

func TestCObjectShadowAndSearchPaths(t *testing.T) {
	zig := setupCObject(t)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	args := []string{"build-obj", "-target", "x86_64-linux-musl", "-OReleaseSmall", "-fstrip", "-lc", "main.c"}
	plain := func(cache string) []byte {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), zig, append(args, "--cache-dir", cache, "-femit-bin=plain.o")...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		return read("plain.o")
	}
	buildObject := func(cache string, wantHits int64) []byte {
		t.Helper()
		b := &build{ctx: t.Context(), opts: options{local: true}}
		if code, err := b.start(zig, append(args, "--cache-dir", cache, "-femit-bin=unit.o")); code != 0 || err != nil || int64(b.hits.Load()) != wantHits {
			t.Fatal(code, err, b.hits.Load())
		}
		data := read("unit.o")
		if err := os.Remove("unit.o"); err != nil {
			t.Fatal(err)
		}
		return data
	}
	write("main.c", "#include \"limits.h\"\nint foo(void) {return CHAR_BIT;}\n")
	before := buildObject("client", 0)
	write("limits.h", "#define CHAR_BIT 25\n")
	want := plain("fresh")
	if bytes.Equal(before, want) || !bytes.Equal(buildObject("client", 0), want) || !bytes.Equal(buildObject("new", 1), want) {
		t.Fatal("new project header must shadow the bundled header on a miss and on replay")
	}
	if err := os.Mkdir("extra", 0700); err != nil {
		t.Fatal(err)
	}
	write("main.c", "#include <limits.h>\nint foo(void) {return CHAR_BIT;}\n")
	write("extra/limits.h", "#define CHAR_BIT 13\n")
	t.Setenv("CPATH", "extra")
	want = plain("search")
	if bytes.Equal(before, want) || runZig(t.Context(), options{local: true}, zig, append(args, "--cache-dir", "extra-cache", "-femit-bin=path.o")) != 0 || !bytes.Equal(read("path.o"), want) {
		t.Fatal("CPATH lookup differed from plain Zig")
	}
}

func TestCObjectRejectsStaleHit(t *testing.T) {
	zig := setupCObject(t)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.c", "#include \"value.h\"\nint value(void) { return VALUE; }\n")
	write("value.h", "#define VALUE 4\n")
	args := []string{"build-obj", "a.c", "-target", "aarch64-linux-musl", "-fstrip", "-OReleaseSmall", "-femit-bin=unit.o"}
	b := &build{ctx: t.Context(), opts: options{local: true}}
	if code, err := b.start(zig, args); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	p, err := b.sources.Plan(b.tool, b.id, b.dir, args, false)
	if err != nil || p.Local() {
		t.Fatal(p, err)
	}
	if _, _, err := b.compile(p); err != nil || b.hits.Load() != 1 {
		t.Fatal("missing client hit", err)
	}
	if err := os.Remove("unit.o"); err != nil {
		t.Fatal(err)
	}
	write("value.h", "#define VALUE 5\n")
	if _, _, err := b.compile(p); err == nil || !strings.Contains(err.Error(), "input changed") {
		t.Fatalf("accepted stale header: %v", err)
	}
	if _, err := os.Stat("unit.o"); !os.IsNotExist(err) {
		t.Fatal("stale object was installed")
	}
	write("value.h", "#define VALUE 6\n")
	p, err = b.sources.Plan(b.tool, b.id, b.dir, args, false)
	if err != nil || p.Local() {
		t.Fatal(p, err)
	}
	if err := os.RemoveAll(filepath.Join(b.store.Dir, "tmp")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.compile(p); !os.IsNotExist(err) {
		t.Fatal("expected private cache failure", err)
	}
}
