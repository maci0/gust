package app

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestExecutionClients(t *testing.T) {
	for _, tool := range []string{"bazel", "buck2"} {
		t.Run(tool, func(t *testing.T) {
			f := newShellFixture(t)
			f.env = append(f.env, "GUST_CONFIG="+f.root, "GUST_WORKERS=gust-unused", "GUST_ROUTE=remote",
				"CC=chosen-compiler", "CCACHE_PREFIX=explicit-prefix", "SOURCE_DATE_EPOCH=123",
				"BUCK_ISOLATION_DIR=private", "BUILD_PATH_PREFIX_MAP=/a=/b")
			f.tool(tool, `
test "$CC" = chosen-compiler
test "$CCACHE_PREFIX" = explicit-prefix
test "$SOURCE_DATE_EPOCH" = 123
test "$BUILD_PATH_PREFIX_MAP" = /a=/b
test "$BUCK_ISOLATION_DIR" = private
cat
printf '<%s>\n' "$@"
printf 'client diagnostic\n' >&2
exit 23`)
			args := []string{tool, "--startup=one two", "build", "//:app", "--remote_header=token=secret", "--", "-x", ""}
			want := "stdin payload\n<" + strings.Join(args[1:], ">\n<") + ">\n"
			for _, prefix := range [][]string{nil, {"--local"}, {"--no-cache"}, {"--workers=gust-unused", "--trace=json"}} {
				out, diag := f.run(23, append(prefix, args...)...)
				if len(prefix) == 2 {
					line, rest, _ := strings.Cut(diag, "\n")
					var e event
					if json.Unmarshal([]byte(line), &e) != nil || e.Event != "pass" || e.Command != tool ||
						!strings.Contains(e.Reason, "Remote Execution API") || strings.Contains(line, "secret") ||
						strings.Contains(line, f.root) || e.Worker != "" || e.Cached {
						t.Fatalf("bad delegation trace %s", line)
					}
					diag = rest
				}
				if out != want || diag != "client diagnostic\n" {
					t.Fatalf("stdout=%q stderr=%q", out, diag)
				}
			}
			if _, err := os.Stat(f.cache); !os.IsNotExist(err) {
				t.Fatal("touched the Gust cache", err)
			}
			f.tool(tool, `
test "$*" = --help
test "$PATH" = "$expected"
test -z "${GUST_INTERNAL_TRAD_DIR-}${GUST_INTERNAL_CPP_SOCKET-}${CCACHE_PREFIX-}"
echo original`)
			f.env = append(f.env, "expected="+f.bin+":/bin", "PATH="+f.tmp+":"+f.bin+":/bin",
				"GUST_INTERNAL_TRAD_DIR="+f.tmp, "CCACHE_PREFIX=/tools/"+cppLauncher, cppSocket+"=/old")
			out, diag := f.run(0, "--trace", "help", tool)
			if out != "original\n" || !strings.Contains(diag, tool+" owns execution") {
				t.Fatalf("nested client: %q %q", out, diag)
			}
			f.tool(tool, `kill -TERM "$$"`)
			cmd := exec.CommandContext(t.Context(), f.exe, tool, "build")
			cmd.Env = f.env
			var exit *exec.ExitError
			if err := cmd.Run(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
				t.Fatalf("lost client signal: %v", err)
			}
		})
	}
}

func TestExecutionClientLaunchErrors(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GUST_INTERNAL_DEPTH", "0")
	t.Setenv("CCACHE_PREFIX", "chosen")
	if code := Main(t.Context(), []string{"buck2", "--help"}, "", ""); code != 127 {
		t.Fatalf("missing client: %d", code)
	}
	if err := os.WriteFile(filepath.Join(dir, "bazel"), []byte("invalid executable"), 0700); err != nil {
		t.Fatal(err)
	}
	if code := Main(t.Context(), []string{"bazel"}, "", ""); code != 126 {
		t.Fatalf("broken client: %d", code)
	}
	t.Setenv("GUST_INTERNAL_DEPTH", "40")
	if code := Main(t.Context(), []string{"buck2"}, "", ""); code != 126 {
		t.Fatalf("recursive client: %d", code)
	}
}
