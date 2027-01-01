package traditional

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/linker"
)

func TestLinkerDependencyFile(t *testing.T) {
	f := setup(t)
	driver, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "main.c"), []byte("int main(void){return 0;}"), 0600); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "PATH="+os.Getenv("PATH"), "CCACHE_DISABLE=1", "TRACE=1")
	plain := func(args ...string) {
		cmd := exec.CommandContext(t.Context(), driver, args...)
		cmd.Dir, cmd.Env = f.dir, f.env
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("linker dependency files unavailable: %v %s", err, output)
		}
	}
	plain("-c", "main.c", "-o", "main.o")
	args := []string{"main.o", "-o", "app", "-Wl,--dependency-file=link.d"}
	plain(args...)
	path := filepath.Join(f.dir, "link.d")
	want, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(want, []byte("main.o")) {
		t.Skip("linker produced no dependency record")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "GUST_LINKER=lld")
	_, trace := f.run(0, append([]string{"gcc"}, args...)...)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) || !strings.Contains(trace, "preserve linker dependency file") {
		t.Fatalf("dependency file changed or route missing: %v %s", err, trace)
	}
}

func TestMain(m *testing.M) {
	if IsLinkShim() {
		os.Exit(LinkShim(context.Background(), os.Args[1:]))
	}
	os.Exit(m.Run())
}

func TestLinkerDisabledByProject(t *testing.T) {
	f := setup(t)
	f.toolchain("cc", "ccache")
	f.script("make", `cc -c a.c -o a.o
cc -fuse-ld=bfd a.o -o app`)
	f.env = append(f.env, "GUST_LINKER=lld", "TRACE=1")
	out, trace := f.run(0, "make")
	if out != "ccache[unset] cc <-c> <a.c> <-o> <a.o>\nccache[unset] cc <-fuse-ld=bfd> <a.o> <-o> <app>\n" ||
		!strings.Contains(trace, "explicit linker selection") {
		t.Fatal(out, trace)
	}
	f.env = append(f.env, "GUST_LINKER=other")
	if _, stderr := f.run(2, "cargo"); !strings.Contains(stderr, "GUST_LINKER must be") {
		t.Fatal(stderr)
	}
}

func TestLinkerReal(t *testing.T) {
	driver, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip(err)
	}
	f := setup(t)
	f.env = append(f.env, "GUST_LINKER=lld", "TRACE=1", "PATH="+f.bin+":"+os.Getenv("PATH"), "CCACHE_DISABLE=1")
	t.Setenv("GUST_CACHE_DIR", filepath.Join(f.dir, "cache"))
	if _, err := linker.Probe(t.Context(), driver, "lld"); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "main.c"), []byte("int main(void) {return 0;}"), 0600); err != nil {
		t.Fatal(err)
	}
	f.script("make", `gcc -c main.c -o main.o
gcc main.o -o app -Wl,-v
./app`)
	f.script("ninja", `gcc main.c -o app -Wl,-v
./app`)
	f.script("cmake", `exec "$CMAKE_C_LINKER_LAUNCHER" "$(command -v gcc)" main.c -o app -Wl,-v`)
	for _, args := range [][]string{{"gcc", "main.c", "-o", "app", "-Wl,-v"}, {"make"}, {"ninja"}, {"cmake", "-S.", "-Bbuild"}} {
		out, diag := f.run(0, args...)
		if !strings.Contains(out+diag, "LLD ") || !strings.Contains(diag, "lld   selected") || strings.Contains(diag, "retry after") {
			t.Fatal(args, out, diag)
		}
	}
}

func TestNativeArchiveOrder(t *testing.T) {
	if _, err := exec.LookPath("ar"); err != nil {
		t.Skip(err)
	}
	for _, cc := range []string{"gcc", "clang"} {
		t.Run(cc, func(t *testing.T) {
			driver, err := exec.LookPath(cc)
			if err != nil {
				t.Skip(err)
			}
			f := setup(t)
			f.env = append(f.env, "PATH="+os.Getenv("PATH"), "CCACHE_DISABLE=1", "LC_ALL=C")
			t.Setenv("GUST_CACHE_DIR", filepath.Join(f.dir, "cache"))
			if _, err := linker.Probe(t.Context(), driver, "lld"); err != nil {
				t.Skip(err)
			}
			for name, text := range map[string]string{
				"first.c":  "int value(void){return 1;}",
				"second.c": "int value(void){return 2;}",
				"wrap.c":   "int value(void); int wrap(void){return value();}",
				"main.c":   "int value(void); int main(void){return value();}",
				"use.c":    "int wrap(void); int main(void){return wrap();}",
				"libs.rsp": "use.o -lfirst -lwrap -l:libsecond.a -L.",
			} {
				if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(tool string, args ...string) (int, string) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), tool, args...)
				cmd.Dir, cmd.Env = f.dir, f.env
				out, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() < 0 {
					t.Fatalf("%s %v: %v %s", tool, args, err, out)
				}
				return cmd.ProcessState.ExitCode(), string(out)
			}
			if code, msg := run(driver, "-c", "first.c", "second.c", "wrap.c", "main.c", "use.c"); code != 0 {
				t.Fatal(msg)
			}
			for _, lib := range []string{"first", "second", "wrap"} {
				if code, msg := run("ar", "rcs", "lib"+lib+".a", lib+".o"); code != 0 {
					t.Fatal(msg)
				}
			}
			for _, tc := range []struct {
				args string
				fast bool
			}{
				{"libfirst.a main.o libsecond.a", false},
				{"libfirst.a main.o", false},
				{"@libs.rsp", false},
				{"main.o libsecond.a", true},
				{"-Wl,--whole-archive libfirst.a -Wl,--no-whole-archive main.o", true},
			} {
				t.Run(tc.args, func(t *testing.T) {
					args := append(strings.Fields(tc.args), "-o", "app")
					code, msg := run(driver, args...)
					executable := filepath.Join(f.dir, "app")
					var want int
					if code == 0 {
						want, _ = run(executable)
						if err := os.Remove(executable); err != nil {
							t.Fatal(err)
						}
					} else if tc.args != "libfirst.a main.o" || !strings.Contains(msg, "value") {
						t.Fatalf("unexpected driver failure: %s", msg)
					}
					settings := []string{"auto", "lld", "mold", "wild"}
					decision := "default   preserve archive order"
					if tc.fast {
						settings = []string{"lld"}
						decision = "lld   selected"
					}
					for _, setting := range settings {
						probe := *f
						probe.t = t
						probe.env = append(slices.Clone(f.env), "GUST_LINKER="+setting, "TRACE=1")
						_, trace := probe.run(code, append([]string{cc}, args...)...)
						if code == 0 {
							got, _ := run(executable)
							if got != want {
								t.Fatalf("%s: got %d, plain driver returned %d", setting, got, want)
							}
							if err := os.Remove(executable); err != nil {
								t.Fatal(err)
							}
						} else {
							probe.env = append(probe.env, "TRACE=0")
							if _, diag := probe.run(code, append([]string{cc}, args...)...); diag != msg {
								t.Fatalf("%s changed diagnostics: %q vs %q", setting, diag, msg)
							}
						}
						if !strings.Contains(trace, decision) || strings.Contains(trace, "retry after") {
							t.Fatalf("%s: %s", setting, trace)
						}
					}
				})
			}
		})
	}
}

func TestCMakeLinkChoices(t *testing.T) {
	t.Setenv("GUST_LINKER", "auto")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CMakeLists.txt"), []byte(`set(CMAKE_CXX_LINKER_LAUNCHER project CACHE STRING "")`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"-DCMAKE_C_LINKER_LAUNCHER=", "-DBUILD_TESTS=OFF"} {
		cmd := exec.Command("cmake", arg)
		cmd.Env = []string{"PATH=/usr/bin"}
		cmd.Dir = dir
		configureCMake(cmd, cmd.Args[1:], "/bin/sh", Options{})
		if slices.Contains(cmd.Env, cmakeLinkCXX+"=/bin/sh") || slices.Contains(cmd.Env, cmakeLinkC+"=/bin/sh") != strings.HasPrefix(arg, "-DBUILD") {
			t.Fatal(cmd.Env)
		}
	}
}

func TestLinkShimErrors(t *testing.T) {
	ctx := t.Context()
	t.Setenv(linkTrace, "")
	t.Setenv(linkWrapper, "")
	t.Setenv("GUST_LINKER", "auto")
	if LinkShim(ctx, nil) != 2 || LinkShim(ctx, []string{"/missing"}) != 127 {
		t.Fatal("invalid invocation")
	}
	driver := filepath.Join(t.TempDir(), "cc")
	if err := os.WriteFile(driver, []byte("invalid program"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, wrapper := range []string{"/missing", driver} {
		t.Setenv(linkWrapper, wrapper)
		if LinkShim(ctx, []string{driver, "-c"}) != 126 {
			t.Fatal(wrapper)
		}
	}
	cmd := exec.Command("make")
	c := compiler{}
	for _, err := range []error{os.ErrNotExist, nil} {
		if _, result := c.installLinkShim(cmd, Options{}, func() (string, error) { return "", err }); result == nil {
			t.Fatal("installed unavailable launcher")
		}
	}
	dir, err := c.installLinkShim(cmd, Options{TraceJSON: true}, os.Executable)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if !slices.Contains(cmd.Env, linkTrace+"=json") {
		t.Fatal(cmd.Env)
	}
	t.Setenv("TMPDIR", driver)
	if code := Run(ctx, "make", nil, Options{}); code != 126 {
		t.Fatal(code)
	}
}
