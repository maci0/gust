package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCObjectRejectsStaleHit(t *testing.T) {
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
	for _, key := range []string{"ZIG_LIBC", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "NIX_CFLAGS_COMPILE", "NIX_CFLAGS_LINK", "NIX_LDFLAGS"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir())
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
}
