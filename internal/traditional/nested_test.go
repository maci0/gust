package traditional

import (
	"os"
	"path/filepath"
	"testing"

	"gust/internal/shim"
)

// Use the same helper process as fixture.run for a second Gust invocation.
// The child inherits the outer Make process's live temporary PATH.
func TestNestedMakeRoutes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, command, want string
	}{
		{"cargo", "gust cargo build", "sccache rustc <-vV>\n"},
		{"cmake", "gust cmake -S . -B build", "ccache[unset] cc <-c> <src.c>\n"},
		{"local", "LOCAL=1 gust cc -c src.c", "cc <-c> <src.c>\n"},
		{"bypass", "BYPASS=1 gust cc -c src.c", "cc <-c> <src.c>\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.env = append(f.env, "TEST_EXE="+exe)
			f.script("gust", `exec "$TEST_EXE" -test.run=^TestRunHelper$ -- "$@"`)
			f.toolchain("cc", "rustc", "ccache", "sccache", "distcc")
			if tc.name == "local" || tc.name == "bypass" {
				f.env = append(f.env, "CCACHE_DISABLE=1", "DISTCC_HOSTS=localhost")
			}
			f.script("make", tc.command)
			f.script("cargo", `exec "$RUSTC_WRAPPER" rustc -vV`)
			f.script("cmake", `exec "$CMAKE_C_COMPILER_LAUNCHER" "$(command -v cc)" -c src.c`)
			if out, diag := f.run(0, "make"); out != tc.want || diag != "" {
				t.Fatalf("got %q, want %q, stderr %q", out, tc.want, diag)
			}
		})
	}
}

func TestMakeConfiguresPersistentCompiler(t *testing.T) {
	f := setup(t)
	f.toolchain("cc", "ccache")
	f.script("make", "cmake -S . -B build")
	// CMake caches an absolute compiler path and reuses it after Make exits.
	f.script("cmake", `printf "%s" "${CC:-$(command -v cc)}"`)
	out, _ := f.run(0, "make")
	if out != filepath.Join(f.bin, "cc") {
		t.Fatalf("configured compiler %q will not survive Make", out)
	}
}

func TestVanishedAutomaticLauncher(t *testing.T) {
	if !shim.Available() {
		t.Skip("requires a Gust build with the embedded shim")
	}
	f := setup(t)
	f.toolchain("cc", "ccache")
	f.env = append(f.env, "TOOLS="+f.bin)
	f.script("make", `/bin/mv "$TOOLS/ccache" "$TOOLS/removed"
exec cc -c "two words.c"`)
	if out, _ := f.run(0, "make"); out != "cc <-c> <two words.c>\n" {
		t.Fatal(out)
	}
}

func TestPackageBuild(t *testing.T) {
	f := setup(t)
	f.toolchain("cc", "ccache")
	f.script("makepkg", `cc -c a.c
cmake -S . -B build
cmake --build build
exit 4`)
	f.script("cmake", `if [ "$1" = --build ]; then exec "$(/bin/cat tree)" "$(command -v cc)" -c built.c; fi
printf "%s" "$CMAKE_C_COMPILER_LAUNCHER" > tree`)
	want := "ccache[unset] cc <-c> <a.c>\nccache[unset] cc <-c> <built.c>\n"
	if out, diag := f.run(4, "makepkg"); out != want || diag != "" {
		t.Fatalf("got %q, want %q, stderr %q", out, want, diag)
	}
}
