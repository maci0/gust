//go:build linux && amd64

package app

import (
	"bytes"
	"debug/elf"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const sharedLibrary = "libvalue.so.1.98.0"

type sharedFixture struct {
	t             testing.TB
	dir, zig, opt string
	env           []string
}

func newSharedFixture(t testing.TB) sharedFixture {
	t.Helper()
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
	dir := t.TempDir()
	f := sharedFixture{t, dir, zig, "-Osmall", []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C", "GUST_WORKERS=off",
		"GUST_ZIG=" + zig, "ZIG_GLOBAL_CACHE_DIR=" + filepath.Join(global, "zig"),
	}}
	if _, v := f.run(zig, "version"); strings.TrimSpace(string(v)) == "0.16.0" {
		f.opt = "-OReleaseSmall"
	}
	f.write("main.zig", "extern fn value() u8; pub fn main() u8 { return value(); }\n")
	f.write("source.zig", "export fn value() u8 { return 7; }\n")
	f.buildLibrary("libvalue.so.1")
	return f
}

func (f sharedFixture) run(tool string, args ...string) (*os.ProcessState, []byte) {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), tool, args...)
	cmd.Dir, cmd.Env = f.dir, f.env
	log, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("%s %v: %v\n%s", tool, args, err, log)
	}
	return cmd.ProcessState, log
}

func (f sharedFixture) write(file, data string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, file), []byte(data), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f sharedFixture) buildLibrary(soname string) {
	f.t.Helper()
	f.run(f.zig, "build-lib", "-j1", "-fstrip", f.opt, "-dynamic", "-fsoname="+soname, "source.zig", "-femit-bin="+sharedLibrary)
}

func (f sharedFixture) link(tool, file, path string, extra ...string) (*os.ProcessState, []byte) {
	f.t.Helper()
	args := []string{"build-exe", "-j1", "-fstrip", f.opt, "main.zig", file, "-rpath", "$ORIGIN/../lib", "-rpath", path, "-femit-bin=consumer"}
	if tool != f.zig {
		args = append([]string{"--local", "--trace=json", "zig"}, args...)
	}
	return f.run(tool, append(args, extra...)...)
}

func (f sharedFixture) output() []byte {
	f.t.Helper()
	output := filepath.Join(f.dir, "consumer")
	b, err := os.ReadFile(output)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.Remove(output); err != nil {
		f.t.Fatal(err)
	}
	return b
}

func (f sharedFixture) clean() {
	f.t.Helper()
	if err := os.RemoveAll(filepath.Join(f.dir, ".zig-cache")); err != nil {
		f.t.Fatal(err)
	}
}

func TestSharedLinkELF(t *testing.T) {
	f := newSharedFixture(t)
	gust := gustBinary(t)
	check := func(label, file, soname, path, want string, extra ...string) {
		t.Helper()
		f.link(f.zig, file, path, extra...)
		ref := f.output()
		_, log := f.link(gust, file, path, extra...)
		assertSingleZigAction(t, label, want, "main", "build-exe", log)
		got := f.output()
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
	check("initial", sharedLibrary, "libvalue.so.1", "first", "local")
	f.clean()
	check("clean", sharedLibrary, "libvalue.so.1", "first", "hit")
	check("path edit", sharedLibrary, "libvalue.so.1", "second", "local")
	// Keep Zig's cache across this edit to catch stale compiler reuse.
	f.buildLibrary("libvalue.so.2")
	check("same filename", sharedLibrary, "libvalue.so.2", "second", "local")
	f.clean()
	check("new dependency", sharedLibrary, "libvalue.so.2", "second", "hit")
	f.write("script.so.1", "INPUT ( "+sharedLibrary+" )\n")
	check("linker script", "script.so.1", "libvalue.so.2", "second", "pass")

	// A private C compiler cache must leave the project's RUNPATH intact.
	f.write("main.zig", "extern fn bridge() u8; pub fn main() u8 { return bridge() - 7; }\n")
	f.write("bridge.c", "extern unsigned char value(void); unsigned char bridge(void) { return value(); }\n")
	rp := ".zig-cache/o/0123456789abcdef0123456789abcdef"
	for _, route := range []string{"local", "hit"} {
		f.clean()
		if err := os.MkdirAll(filepath.Join(f.dir, rp), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(filepath.Join(f.dir, sharedLibrary), filepath.Join(f.dir, rp, sharedLibrary)); err != nil {
			t.Fatal(err)
		}
		check("mixed C link", rp+"/"+sharedLibrary, "libvalue.so.2", rp, route, "bridge.c")
	}
}

func TestSharedLinkRunOrigin(t *testing.T) {
	f := newSharedFixture(t)
	// Only Zig's global-cache executable resolves this $ORIGIN to the
	// directory containing the SONAME link.
	root := filepath.Join(f.dir, "runtime")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(f.dir, sharedLibrary), filepath.Join(root, "libvalue.so.1")); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "ZIG_GLOBAL_CACHE_DIR="+filepath.Join(root, "zig"))
	f.write("run.zig", "extern fn value() u8; pub fn main() u8 { return value() - 7; }\n")
	args := []string{"run", "-j1", "-fstrip", f.opt, "run.zig", sharedLibrary, "-rpath", "$ORIGIN/../../.."}
	f.run(f.zig, args...)
	_, log := f.run(gustBinary(t), append([]string{"--local", "--trace=json", "zig"}, args...)...)
	assertSingleZigAction(t, "run origin", "pass", "", "", log)
}

var sharedBaseline = flag.String("shared-baseline", "", "Gust executable before shared consumer caching")
var sharedGust = flag.String("shared-gust", "", "Gust executable with shared consumer caching")

func BenchmarkSharedLink(b *testing.B) {
	if *sharedBaseline == "" || *sharedGust == "" {
		b.Skip("provide -shared-baseline and -shared-gust")
	}
	for _, route := range []struct{ name, tool, want string }{
		{"plain", "", ""}, {"baseline", *sharedBaseline, "pass"}, {"candidate", *sharedGust, "hit"},
	} {
		b.Run(route.name, func(b *testing.B) {
			f := newSharedFixture(b)
			f.link(f.zig, sharedLibrary, "second")
			expected := f.output()
			f.clean()
			tool := route.tool
			if tool == "" {
				tool = f.zig
			}
			f.link(tool, sharedLibrary, "second")
			if !bytes.Equal(f.output(), expected) {
				b.Fatal("initial link differs from plain Zig")
			}
			var cpu time.Duration
			var rss int64
			b.StopTimer()
			b.ResetTimer()
			for range b.N {
				f.clean()
				b.StartTimer()
				ps, log := f.link(tool, sharedLibrary, "second")
				b.StopTimer()
				cpu += ps.UserTime() + ps.SystemTime()
				rss += ps.SysUsage().(*syscall.Rusage).Maxrss
				if !bytes.Equal(f.output(), expected) {
					b.Fatal("clean link differs from plain Zig")
				}
				if route.want != "" {
					assertSingleZigAction(b, route.name, route.want, "main", "build-exe", log)
				}
			}
			b.ReportMetric(float64(cpu.Microseconds())/float64(b.N), "cpu-us/op")
			b.ReportMetric(float64(rss)/float64(b.N), "peak-KiB/op")
		})
	}
}
