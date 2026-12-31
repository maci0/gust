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

	"gust/internal/fleet"
	"gust/internal/rebrewcompile"
)

func TestRebrewDelegation(t *testing.T) {
	for _, runner := range []string{"wine", "wibo", "zine"} {
		t.Run(runner, func(t *testing.T) {
			f := newShellFixture(t)
			f.env = append(f.env, "REBREW_RUNNER="+runner, "REBREW_EXECUTION_BACKEND=unshare")
			f.tool("rebrew", `
read -r line
printf '%s\n' "$REBREW_RUNNER" "$REBREW_EXECUTION_BACKEND" "$PWD" "$line"
printf '<%s>\n' "$@"
printf 'original diagnostic\n' >&2
exit 23
`)
			args := []string{"rebrew", "build", "driver", "cl", "--", "/c", "/Foobj dir/out.obj", ""}
			want := runner + "\nunshare\n" + f.root + "\nstdin payload\n<build>\n<driver>\n<cl>\n<-->\n</c>\n</Foobj dir/out.obj>\n<>\n"
			out, diag := f.run(23, args...)
			if out != want || diag != "original diagnostic\n" {
				t.Fatalf("stdout=%q stderr=%q", out, diag)
			}
			out, diag = f.run(23, append([]string{"--trace=json"}, args...)...)
			trace, original, _ := strings.Cut(diag, "\n")
			var event map[string]string
			if err := json.Unmarshal([]byte(trace), &event); err != nil ||
				event["event"] != "rebrew_delegate" || event["reason"] == "" ||
				out != want || original != "original diagnostic\n" {
				t.Fatalf("stdout=%q stderr=%q", out, diag)
			}
			if _, err := os.Stat(f.cache); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("delegation touched Gust cache: %v", err)
			}
		})
	}
}

func TestRebrewProcessReplacement(t *testing.T) {
	f := newShellFixture(t)
	f.tool("rebrew", `kill -TERM "$$"`)
	cmd := exec.CommandContext(t.Context(), f.exe, "rebrew")
	cmd.Env = f.env
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatalf("want Rebrew's SIGTERM, got %v", err)
	}
	f.env = append(f.env, "PATH="+f.bin)
	if err := os.Remove(filepath.Join(f.bin, "rebrew")); err != nil {
		t.Fatal(err)
	}
	f.run(127, "rebrew", "--version")
}

func TestRebrewWorkerSocketOptIn(t *testing.T) {
	f := newShellFixture(t)
	f.tool("rebrew", `
if [ -S "${GUST_REBREW_SOCKET:-}" ]; then
  printf 'worker socket\n'
else
  printf 'plain\n'
fi
`)
	f.env = append(f.env, "GUST_REBREW=sortie", "GUST_WORKERS=gust-fixture")
	stdout, _ := f.run(0, "rebrew", "verify", "-j80")
	if stdout != "worker socket\n" {
		t.Fatalf("expected private socket, got %q", stdout)
	}
	for _, mode := range []string{"--local", "--no-cache"} {
		stdout, _ := f.run(0, mode, "rebrew", "verify", "-j80")
		if stdout != "plain\n" {
			t.Errorf("%s opened a worker socket: %q", mode, stdout)
		}
	}
	config := filepath.Join(f.root, "workers.json")
	if err := os.WriteFile(config, []byte(`{"workers":["gust-fixture"],"rebrew":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env[:len(f.env)-2], "GUST_CONFIG="+config)
	stdout, _ = f.run(0, "rebrew", "verify", "-j80")
	if stdout != "worker socket\n" {
		t.Fatalf("saved opt-in did not open a socket: %q", stdout)
	}
	f.env = append(f.env, "GUST_REBREW=off")
	stdout, _ = f.run(0, "rebrew", "verify", "-j80")
	if stdout != "plain\n" {
		t.Fatalf("environment opt-out opened a socket: %q", stdout)
	}
}

func TestCMakeRebrewWorkerSocket(t *testing.T) {
	f := newShellFixture(t)
	f.tool("cmake", `
test "$*" = '--build existing -j8' || exit 3
test "$CMAKE_C_COMPILER_LAUNCHER" = original || exit 4
exec rebrew build driver cl
`)
	f.tool("rebrew", `
test "$*" = 'build driver cl' || exit 5
if [ -S "${GUST_REBREW_SOCKET:-}" ]; then
  printf '%s\n' "$GUST_REBREW_SOCKET"
elif [ -n "${GUST_REBREW_SOCKET:-}" ]; then
  printf 'stale socket\n'
else
  printf 'local\n'
fi
exit 23
`)
	f.env = append(f.env, "CMAKE_C_COMPILER_LAUNCHER=original", "GUST_WORKERS=gust-fixture", "GUST_REBREW=sortie")
	build := []string{"cmake", "--build", "existing", "-j8"}
	stdout, _ := f.run(23, build...)
	socket := strings.TrimSpace(stdout)
	if !filepath.IsAbs(socket) || filepath.Base(socket) != "compiler.sock" {
		t.Fatalf("expected private socket from the CMake child, got %q", stdout)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("CMake left a compiler socket: %v", err)
	}
	f.env = append(f.env, rebrewSocketEnv+"="+socket)
	for _, flag := range []string{"--local", "--no-cache"} {
		stdout, _ := f.run(23, append([]string{flag}, build...)...)
		if stdout != "local\n" {
			t.Errorf("%s forwarded an inherited Rebrew route: %q", flag, stdout)
		}
	}
}

func TestRebrewWorkerCompilerFailureAndFallback(t *testing.T) {
	image := "sha256:" + strings.Repeat("a", 64)
	action := rebrewcompile.Action{
		Version: 1, Image: image, Profile: "msvc-6.0-sp5", Runner: "wine", TimeoutMS: 3000,
		Args: []string{"/c", "broken.c"}, Inputs: map[string][]byte{"broken.c": []byte("#error broken")}, Outputs: []string{"broken.obj"},
	}
	peer := filepath.Join(t.TempDir(), "sortie")
	workers := rebrewWorkers{
		config: fleet.Config{Sortie: peer, Workers: []string{"gust-fixture"}},
		ready:  make(chan string, 1),
	}
	workers.ready <- "gust-fixture"
	prepare := func(body string) {
		t.Helper()
		script := "#!/bin/sh\nset -eu\ntest \"$*\" = 'exec gust-fixture -- " + rebrewWorkerCommand + "'\ncat >/dev/null\n" + body + "\n"
		if err := os.WriteFile(peer, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	prepare(`printf '%s\n' '{"decision":"compiled","image":"` + image + `","exit_code":2,"stderr":"broken"}'`)
	result := workers.compile(t.Context(), action)
	if result.Decision != "compiled" || result.ExitCode != 2 || result.Stderr != "broken" {
		t.Fatalf("compiler failure was lost: %+v", result)
	}
	prepare("exit 23")
	if result := workers.compile(t.Context(), action); result.Decision != "local" {
		t.Fatalf("lost worker did not fall back: %+v", result)
	}
}

func TestRebrewReadsCurrentInputsOnEveryInvocation(t *testing.T) {
	f := newShellFixture(t)
	f.tool("rebrew", `
cat source generated runner compiler sdk isolation
printf 'ran driver\n' >&2
`)
	inputs := []string{"source", "generated", "runner", "compiler", "sdk", "isolation"}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range inputs {
		write(name, name+"-original\n")
	}
	want := strings.Join(inputs, "-original\n") + "-original\n"
	check := func() {
		t.Helper()
		out, diag := f.run(0, "rebrew", "build", "driver", "cl", "--", "/c")
		if out != want || diag != "ran driver\n" {
			t.Fatalf("stdout=%q stderr=%q", out, diag)
		}
	}
	check()
	check()
	for _, name := range inputs {
		write(name, name+"-modified\n")
		want = strings.Replace(want, name+"-original\n", name+"-modified\n", 1)
		check()
	}
}
