package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	builtGust string
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if builtGust != "" {
		_ = os.RemoveAll(filepath.Dir(builtGust))
	}
	os.Exit(code)
}

func gustBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "gust-app-test-")
		if err != nil {
			buildErr = err
			return
		}
		builtGust = filepath.Join(dir, "gust")
		cmd := exec.Command("go", "build", "-trimpath", "-o", builtGust, "../../cmd/gust")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &exec.Error{Name: string(out), Err: err}
		}
	})
	if buildErr != nil {
		t.Fatalf("build gust binary: %v", buildErr)
	}
	return builtGust
}

type shellFixture struct {
	t     *testing.T
	exe   string
	root  string
	bin   string
	tmp   string
	cache string
	env   []string
}

func newShellFixture(t *testing.T) *shellFixture {
	t.Helper()
	exe := gustBinary(t)
	root := t.TempDir()
	bin := filepath.Join(root, "tools 'one'")
	tmp := filepath.Join(root, "tmp dir")
	cache := filepath.Join(root, "cache")
	for _, dir := range []string{bin, tmp} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{
		"PATH=" + bin + ":/usr/bin:/bin",
		"HOME=" + root,
		"TMPDIR=" + tmp,
		"GUST_CACHE_DIR=" + cache,
		"GORACE=atexit_sleep_ms=0",
	}
	return &shellFixture{t: t, exe: exe, root: root, bin: bin, tmp: tmp, cache: cache, env: env}
}

func (f *shellFixture) tool(name, body string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.bin, name), []byte("#!/bin/sh\nset -eu\n"+body+"\n"), 0700); err != nil {
		f.t.Fatal(err)
	}
}

func (f *shellFixture) run(code int, args ...string) (string, string) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.exe, args...)
	cmd.Dir = f.root
	cmd.Env = f.env
	cmd.Stdin = strings.NewReader("stdin payload\n")
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	err := cmd.Run()
	if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		f.t.Fatalf("%q expected exit %d, got %v\nstdout=%q\nstderr=%q", args, code, err, out.String(), diag.String())
	}
	leftover, err := os.ReadDir(f.tmp)
	if err != nil || len(leftover) != 0 {
		f.t.Fatalf("temporary files left behind: %v %v", leftover, err)
	}
	return out.String(), diag.String()
}

func TestShellDetection(t *testing.T) {
	for _, yes := range []string{"sh", "bash", "zsh", "dash", "fish", "/bin/sh", "/usr/bin/zsh", "/opt/shells/fish"} {
		if !isShell(yes) {
			t.Errorf("expected %q to be recognized as a shell", yes)
		}
	}
	for _, no := range []string{"", "-h", "not-a-shell", "python3", "grep"} {
		if isShell(no) {
			t.Errorf("expected %q not to be recognized as a shell", no)
		}
	}
}

func TestRemovePathDir(t *testing.T) {
	for _, tc := range []struct {
		in, dir, want string
	}{
		{"/a:/b:/c", "/b", "/a:/c"},
		{"/b:/b:/a:/b", "/b", "/a"},
		{":/b::", "/b", "::"},
		{"/b", "/b", ""},
		{"/b2:/x/b", "/b", "/b2:/x/b"},
		{"/a:/c", "", "/a:/c"},
		{"", "/b", ""},
	} {
		if got := removePathDir(tc.in, tc.dir); got != tc.want {
			t.Errorf("removePathDir(%q, %q) = %q, want %q", tc.in, tc.dir, got, tc.want)
		}
	}
}

func TestShellInterceptsInstalledToolsOnly(t *testing.T) {
	for _, shell := range []string{"sh", "bash", "zsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		t.Run(shell, func(t *testing.T) {
			f := newShellFixture(t)
			f.tool("ccache", `printf 'ccache '; exec "$@"`)
			f.tool("cc", `printf 'cc<%s>' "$*"; printf ' path=%s\n' "$PATH"`)
			f.tool("make", `printf 'make[%s]\n' "$*"; cc -c demo.c`)
			f.tool("zig", `printf 'zig[%s] path=%s\n' "$*" "$PATH"`)
			f.tool("ordinary", `printf 'ordinary[%s]\n' "$*"`)
			absent := "clang++"
			for _, dir := range []string{f.bin, "/usr/bin", "/bin"} {
				if _, err := os.Stat(filepath.Join(dir, absent)); err == nil {
					absent = ""
					break
				}
			}

			script := `
set -eu
echo "normal: $(ordinary a b)"
printf 'stdin: '; read -r line; echo "$line"
echo "make_path=$(command -v make)"
echo "ordinary_path=$(command -v ordinary)"
make -j2 all
zig version
cc -c direct.c
echo "diag" >&2
`
			if absent != "" {
				script += `if command -v ` + absent + ` >/dev/null 2>&1; then echo "shadowed-absent"; exit 9; fi` + "\n"
			}
			script += "exit 17\n"

			out, diag := f.run(17, "--trace", shell, "-c", script)
			if !strings.Contains(out, "normal: ordinary[a b]\n") {
				t.Fatalf("ordinary command altered: %q", out)
			}
			if !strings.Contains(out, "stdin: stdin payload\n") {
				t.Fatalf("stdin not forwarded: %q", out)
			}
			if !strings.Contains(out, "make_path="+f.tmp) {
				t.Fatalf("make was not intercepted through shim dir: %q", out)
			}
			if !strings.Contains(out, "ordinary_path="+filepath.Join(f.bin, "ordinary")+"\n") {
				t.Fatalf("ordinary command path changed: %q", out)
			}
			if !strings.Contains(out, "make[-j2 all]\nccache cc<-c demo.c> path="+f.bin+":/usr/bin:/bin\n") {
				t.Fatalf("make did not delegate cc cleanly: %q", out)
			}
			if !strings.Contains(out, "zig[version] path="+f.bin+":/usr/bin:/bin\n") {
				t.Fatalf("zig saw stale shim dir on PATH: %q", out)
			}
			if !strings.Contains(out, "ccache cc<-c direct.c> path="+f.bin+":/usr/bin:/bin\n") {
				t.Fatalf("direct cc was not wrapped cleanly: %q", out)
			}
			if !strings.Contains(diag, "gust: make") || !strings.Contains(diag, "gust: cc") || !strings.HasSuffix(diag, "diag\n") {
				t.Fatalf("expected trace and stderr preserved, got %q", diag)
			}
		})
	}
}

func TestShellWorkersApplyOnlyToZig(t *testing.T) {
	f := newShellFixture(t)
	f.tool("ccache", `printf 'ccache '; exec "$@"`)
	f.tool("cc", `printf 'cc[%s]\n' "$*"`)
	f.tool("make", `cc -c a.c`)
	f.tool("zig", `printf 'zig[%s]\n' "$*"`)

	out, _ := f.run(0, "--workers=gust-1,gust-2", "--via=gateway", "sh", "-c", "make && zig version")
	if out != "ccache cc[-c a.c]\nzig[version]\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestShellBypassAndNestedGust(t *testing.T) {
	f := newShellFixture(t)
	f.tool("ccache", `printf 'ccache '; exec "$@"`)
	f.tool("cc", `printf 'cc[%s]\n' "$*"`)
	f.tool("make", `cc -c a.c`)

	// --no-cache leaves PATH and compilers untouched.
	out, diag := f.run(0, "--no-cache", "sh", "-c", `printf '%s|%s\n' "${GUST_INTERNAL_SHELL_DIR-unset}" "$PATH"; make`)
	want := "unset|" + f.bin + ":/usr/bin:/bin\ncc[-c a.c]\n"
	if out != want || diag != "" {
		t.Fatalf("bypass want %q stderr %q, got %q stderr %q", want, "", out, diag)
	}

	// Explicit gust --no-cache inside gust --trace sh overrides shell defaults cleanly.
	out, diag = f.run(0, "--trace", "sh", "-c", shellQuote(f.exe)+" --no-cache make")
	if out != "cc[-c a.c]\n" || diag != "" {
		t.Fatalf("nested explicit gust failed: out=%q diag=%q", out, diag)
	}
	out, diag = f.run(0, "--trace", "sh", "-c", shellQuote(f.exe)+" --trace --no-cache make")
	if out != "cc[-c a.c]\n" || !strings.Contains(diag, "pass through") {
		t.Fatalf("nested explicit gust trace failed: out=%q diag=%q", out, diag)
	}

	// Nested gust sh cleans up its own temp dir without breaking the outer shell.
	out, _ = f.run(0, "sh", "-c", `outer="$GUST_INTERNAL_SHELL_DIR"; `+shellQuote(f.exe)+` sh -c 'test "$GUST_INTERNAL_SHELL_DIR" != "'"$outer"'" && make'; make`)
	if out != "ccache cc[-c a.c]\nccache cc[-c a.c]\n" {
		t.Fatalf("nested shell failed: %q", out)
	}
}

func TestShellSurvivesSIGINT(t *testing.T) {
	f := newShellFixture(t)
	ctx, cancel := context.WithTimeout(f.t.Context(), 10*time.Second)
	defer cancel()
	ready := filepath.Join(f.root, "ready")
	script := `trap 'echo caught' INT; echo ready > ` + shellQuote(ready) + `; read -r line; echo "done:$line"`
	cmd := exec.CommandContext(ctx, f.exe, "sh", "-c", script)
	cmd.Dir = f.root
	cmd.Env = f.env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shell did not become ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := stdin.Write([]byte("ok\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("gust exited with error after SIGINT: %v (out=%q)", err, out.String())
	}
	if !strings.Contains(out.String(), "done:ok\n") {
		t.Fatalf("shell did not survive SIGINT: %q", out.String())
	}
}

func TestShellUnknownToolStillFails(t *testing.T) {
	f := newShellFixture(t)
	_, diag := f.run(2, "not-a-tool")
	if !strings.Contains(diag, `unknown command "not-a-tool"`) {
		t.Fatalf("unexpected stderr: %q", diag)
	}
}
