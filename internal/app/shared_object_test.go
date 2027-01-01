//go:build linux && amd64

package app

import (
	"bytes"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSharedLinkELF(t *testing.T) {
	name := os.Getenv("GUST_TEST_ZIG")
	if name == "" {
		t.Skip("set GUST_TEST_ZIG to zig or zig16")
	}
	zig, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	global, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	dir, gust := t.TempDir(), gustBinary(t)
	run := func(tool string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C", "GUST_WORKERS=off",
			"GUST_ZIG=" + zig, "ZIG_GLOBAL_CACHE_DIR=" + filepath.Join(global, "zig")}
		log, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", tool, args, err, log)
		}
		return log
	}
	opt := "-Osmall"
	if strings.TrimSpace(string(run(zig, "version"))) == "0.16.0" {
		opt = "-OReleaseSmall"
	}
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.zig", "extern fn value() u8; pub fn main() u8 { return value(); }\n")
	write("source.zig", "export fn value() u8 { return 7; }\n")
	const library = "libvalue.so.1.98.0"
	buildLibrary := func(soname string) {
		t.Helper()
		run(zig, "build-lib", "-j1", "-fstrip", opt, "-dynamic", "-fsoname="+soname, "source.zig", "-femit-bin="+library)
	}
	output := filepath.Join(dir, "consumer")
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(output); err != nil {
			t.Fatal(err)
		}
		return b
	}
	check := func(label, file, soname, path, want string) {
		t.Helper()
		args := []string{"build-exe", "-j1", "-fstrip", opt, "main.zig", file, "-rpath", "$ORIGIN/../lib", "-rpath", path, "-femit-bin=consumer"}
		run(zig, args...)
		ref := read()
		if err := os.RemoveAll(filepath.Join(dir, ".zig-cache")); err != nil {
			t.Fatal(err)
		}
		log := run(gust, append([]string{"--local", "--trace=json", "zig"}, args...)...)
		assertSingleZigAction(t, label, want, "main", "build-exe", log)
		got := read()
		if !bytes.Equal(got, ref) {
			t.Fatalf("%s differs from plain Zig", label)
		}
		exe, err := elf.NewFile(bytes.NewReader(got))
		if err != nil {
			t.Fatal(err)
		}
		libs, err := exe.ImportedLibraries()
		if err != nil || !slices.Contains(libs, soname) {
			t.Fatalf("%s: DT_NEEDED %q, expected %q: %v", label, libs, soname, err)
		}
		rp, err := exe.DynString(elf.DT_RUNPATH)
		if err != nil || !slices.Equal(rp, []string{"$ORIGIN/../lib:" + path}) {
			t.Fatalf("%s: DT_RUNPATH %q: %v", label, rp, err)
		}
	}
	buildLibrary("libvalue.so.1")
	check("initial", library, "libvalue.so.1", "first", "local")
	check("clean", library, "libvalue.so.1", "first", "hit")
	check("path edit", library, "libvalue.so.1", "second", "local")
	buildLibrary("libvalue.so.2")
	check("same filename", library, "libvalue.so.2", "second", "local")
	check("new dependency", library, "libvalue.so.2", "second", "hit")
	write("script.so.1", "INPUT ( "+library+" )\n")
	check("linker script", "script.so.1", "libvalue.so.2", "second", "pass")
}
