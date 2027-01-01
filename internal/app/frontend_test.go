package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrontendPass(t *testing.T) {
	f := newShellFixture(t)
	f.env = append(f.env, "GUST_CPP_SCAN_JOBS=invalid", "CC=gcc -m64")
	for _, tool := range []string{"./configure", "autoreconf", "meson", "bitbake", "scons"} {
		f.tool(filepath.Base(tool), `test -z "${GUST_INTERNAL_TRAD_DIR-}${GUST_INTERNAL_CPP_SOCKET-}"
printf '%s\n' "$CC" "$@"
echo warning >&2
exit 37`)
		if tool == "./configure" {
			if err := os.Symlink(filepath.Join(f.bin, "configure"), filepath.Join(f.root, "configure")); err != nil {
				t.Fatal(err)
			}
		}
		out, diag := f.run(37, "--trace=json", tool, "--help", "two words")
		line, rest, _ := strings.Cut(diag, "\n")
		var ev event
		if out != "gcc -m64\n--help\ntwo words\n" || rest != "warning\n" ||
			json.Unmarshal([]byte(line), &ev) != nil || ev.Event != "pass" || ev.Command != filepath.Base(tool) || ev.Reason == "" {
			t.Fatalf("%s stdout %q diagnostic %q", tool, out, diag)
		}
	}
}

func TestFrontendCalls(t *testing.T) {
	t.Setenv("GUST_INTERNAL_DEPTH", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SCONSFLAGS", "")
	for _, name := range []string{"./configure", "bitbake", "meson", "scons"} {
		if code, ok := runTool(t.Context(), options{local: true}, name, []string{"compile"}); code != 127 || !ok {
			t.Errorf("%s code %d, handled %t", name, code, ok)
		}
	}
}

func TestShellMeson(t *testing.T) {
	f := newShellFixture(t)
	if err := os.WriteFile(filepath.Join(f.root, "build.ninja"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	f.tool("ninja", `test "$*" = "-n build.ninja"; echo "ninja: no work to do."`)
	f.tool("meson", `test "$1" = compile; gcc -c "$2"`)
	f.tool("gcc", `printf 'gcc %s\n' "$*"`)
	f.tool("ccache", `printf 'ccache '; exec "$@"`)
	for _, args := range [][]string{{"meson", "compile", "one two.c"}, {"sh", "-c", "meson compile 'one two.c'"}} {
		out, _ := f.run(0, append([]string{"--local"}, args...)...)
		if out != "ccache gcc -c one two.c\n" {
			t.Fatalf("%q: %s", args, out)
		}
	}
}
