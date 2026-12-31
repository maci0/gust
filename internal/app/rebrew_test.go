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
