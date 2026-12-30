package traditional

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func nativeShim(t *testing.T) string {
	t.Helper()
	shim := os.Getenv("GUST_TEST_SHIM")
	if shim == "" {
		t.Skip("set GUST_TEST_SHIM to the native Zig shim")
	}
	shim, err := filepath.Abs(shim)
	if err != nil {
		t.Fatal(err)
	}
	return shim
}

// Exercise argv[0] dispatch in the real native payload. A fake wrapper
// records exactly which compiler it received and replaces itself with it.
// Both stages must see a clean environment and the compiler must keep the
// original PID, argument boundaries, stdio and exit status.
func TestNativeDelegation(t *testing.T) {
	shim := nativeShim(t)
	f := setup(t)
	real := func(name string) string { return filepath.Join(f.bin, name) }
	const clean = `
case "$(set)" in *GUST_INTERNAL_TRAD_*) echo 'leaked dispatch settings' >&2; exit 91 ;; esac
`
	const wrapper = clean + `
test -z "${WRAPPED-}" || exit 92
export WRAPPED=1
printf '%s\000' "$0" "$1"
exec "$@"`
	const compiler = clean + `
IFS= read -r input
printf '%s\000' "$$" "$0" "$input" "$PATH" "$CCACHE_PREFIX" "$CCACHE_PREFIX_CPP" "$CCACHE_REMOTE_STORAGE" "$SCCACHE_IGNORE_SERVER_IO_ERROR" "$@"
printf 'compiler diagnostic\n' >&2
exit "$STATUS"`

	// The private path appears twice, next to a similarly named directory
	// and empty entries. A bare compiler must search the cleaned PATH.
	path := ":" + f.tmp + "-other::" + f.bin + ":"
	base := []string{
		"HOME=" + f.dir, "CCACHE_PREFIX=original", "CCACHE_PREFIX_CPP=old",
		"CCACHE_REMOTE_STORAGE=local", "SCCACHE_IGNORE_SERVER_IO_ERROR=0",
	}
	env := []string{
		"PATH=:" + f.tmp + path + f.tmp + ":",
		"GUST_INTERNAL_TRAD_DIR=" + f.tmp,
		"GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX=",
		"GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX_CPP=",
		"GUST_INTERNAL_TRAD_SET_CCACHE_REMOTE_STORAGE=",
		"GUST_INTERNAL_TRAD_SET_SCCACHE_IGNORE_SERVER_IO_ERROR=1",
		"GUST_INTERNAL_TRAD_C_TRACE=C route",
		"GUST_INTERNAL_TRAD_RUST_TRACE=Rust route",
	}
	aliases := []struct{ name, key string }{
		{"cc", "CC"}, {"c++", "CXX"}, {"gcc", "GCC"}, {"g++", "GXX"},
		{"clang", "CLANG"}, {"clang++", "CLANGXX"},
		{"ccache", "CCACHE"}, {"sccache", "SCCACHE"}, {"distcc", "DISTCC"},
		{"gust-cc", ""}, {"gust-rustc", ""},
	}
	for _, alias := range aliases {
		if err := os.Symlink(shim, filepath.Join(f.tmp, alias.name)); err != nil {
			t.Fatal(err)
		}
		if alias.key != "" {
			env = append(env, "GUST_INTERNAL_TRAD_TOOL_"+alias.key+"="+real(alias.name))
		}
	}
	for _, name := range []string{"cc", "c++", "gcc", "g++", "clang", "clang++", "rustc"} {
		f.script(name, compiler)
	}
	for _, name := range []string{"ccache", "sccache", "distcc"} {
		f.script(name, wrapper)
	}

	for _, tc := range []struct {
		name, alias, target, backend, route string
		status                              int
	}{
		{"CC", "cc", "cc", "ccache", "C", 0},
		{"CXX", "c++", "c++", "ccache", "C", 37},
		{"GCC", "gcc", "gcc", "distcc", "C", 0},
		{"GXX", "g++", "g++", "distcc", "C", 64},
		{"Clang", "clang", "clang", "sccache", "C", 0},
		{"ClangXX", "clang++", "clang++", "sccache", "C", 1},
		{"CMake", "gust-cc", "clang++", "ccache", "C", 2},
		{"Cargo", "gust-rustc", "rustc", "sccache", "Rust", 101},
		{"explicit-ccache", "ccache", "gcc", "ccache", "explicit", 0},
		{"explicit-sccache", "sccache", "clang", "sccache", "explicit", 3},
		{"explicit-distcc", "distcc", "c++", "distcc", "explicit", 0},
		{"CMake-with-ccache", "gust-cc", "c++", "ccache", "nested", 0},
		{"Cargo-with-sccache", "gust-rustc", "rustc", "sccache", "nested", 0},
		{"no-backend", "cc", "cc", "", "direct", 27},
		{"bare-compiler", "gust-cc", "gcc", "", "direct", 0},
		{"plain-CMake", "gust-cc", "cc", "", "plain", 0},
		{"plain-Cargo", "gust-rustc", "rustc", "", "plain", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags := []string{"-c", "two words", "", "$HOME", "'*", "$(echo x)", "line\nbreak", "\\"}
			args := flags
			first := real(tc.target)
			if tc.route == "explicit" || tc.route == "direct" && tc.alias != tc.target {
				first = tc.target
			}
			if tc.alias != tc.target {
				args = append([]string{first}, flags...)
			}
			if tc.route == "nested" {
				// The build tool resolved an explicit launcher on Gust's PATH.
				args = append([]string{filepath.Join(f.tmp, tc.backend)}, args...)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(f.tmp, tc.alias), args...)
			if tc.alias == tc.target {
				cmd.Args[0] = tc.alias
			}
			cmd.Dir = f.dir
			cmd.Env = append([]string{}, base...)
			wantPath := path
			if tc.route == "plain" {
				wantPath = f.bin
				cmd.Env = append(cmd.Env, "PATH="+wantPath)
			} else {
				cmd.Env = append(cmd.Env, env...)
				c := real("ccache")
				if tc.route == "C" {
					c = real(tc.backend)
				} else if tc.route == "direct" {
					c = ""
				}
				cmd.Env = append(cmd.Env, "GUST_INTERNAL_TRAD_C="+c, "GUST_INTERNAL_TRAD_RUST="+real("sccache"))
			}
			cmd.Env = append(cmd.Env, "STATUS="+strconv.Itoa(tc.status))
			const input = "  stdin \\ payload  "
			cmd.Stdin = strings.NewReader(input + "\n")
			var out, diag bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diag
			if err := cmd.Run(); ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.status {
				t.Fatalf("expected exit %d, got %v, stderr %q", tc.status, err, diag.String())
			}
			var fields []string
			if tc.backend != "" {
				fields = append(fields, real(tc.backend), first)
			}
			fields = append(fields, strconv.Itoa(cmd.Process.Pid), real(tc.target), input, wantPath)
			settings := []string{"original", "old", "local", "0"}
			if tc.route == "C" {
				settings = []string{"", "", "", "1"}
			} else if tc.route == "Rust" {
				settings[3] = "1"
			}
			fields = append(fields, settings...)
			fields = append(fields, flags...)
			if want := strings.Join(fields, "\x00") + "\x00"; out.String() != want {
				t.Errorf("compiler output %q, want %q", out.String(), want)
			}
			head, ok := strings.CutSuffix(diag.String(), "compiler diagnostic\n")
			if !ok {
				t.Errorf("lost compiler diagnostic in %q", diag.String())
			}
			if tc.route == "C" || tc.route == "Rust" {
				if !strings.Contains(head, tc.route+" route [Zig shim]") || strings.Count(head, "\n") != 1 {
					t.Errorf("expected one trace for %s, got %q", tc.route, head)
				}
			} else if head != "" {
				t.Errorf("unexpected diagnostics %q", diag.String())
			}
		})
	}
}

// Exercise the ccache to distcc handoff with recording tools.
// A recipe can set CCACHE_PREFIX after the launcher picks a default.
func TestNativeCachePrefix(t *testing.T) {
	shim := nativeShim(t)
	for _, tc := range []struct {
		name, requested, supplied, want string
	}{
		{"automatic", "distcc", "", "ccache[distcc] distcc cc"},
		{"configured", "distcc", "CCACHE_PREFIX=configured", "ccache[configured] configured cc"},
		{"disabled", "distcc", "CCACHE_PREFIX=", "ccache[] cc"},
		{"local", "", "CCACHE_PREFIX=configured", "ccache[] cc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.toolchain("ccache", "distcc", "configured", "cc")
			path := filepath.Join(f.tmp, "cc")
			if err := os.Symlink(shim, path); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, path, "-c", "two words.c")
			cmd.Dir = f.dir
			cmd.Env = append(f.env,
				"GUST_INTERNAL_TRAD_TOOL_CC="+filepath.Join(f.bin, "cc"),
				"GUST_INTERNAL_TRAD_C="+filepath.Join(f.bin, "ccache"),
				"GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX="+tc.requested)
			if tc.supplied != "" {
				cmd.Env = append(cmd.Env, tc.supplied)
			}
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != tc.want+" <-c> <two words.c>\n" {
				t.Fatalf("prefix dispatch through %s: %q (%v)", tc.want, out, err)
			}
		})
	}
}
