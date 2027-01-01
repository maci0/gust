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

func TestNixLauncher(t *testing.T) {
	f := newShellFixture(t)
	f.env = append(f.env, "PATH="+f.bin, "NIX_CONFIG=sandbox = true\nsubstitute = true",
		"NIX_REMOTE=daemon", "GUST_WORKERS=gust-unused", "GUST_SORTIE=/missing")
	f.tool("nix", `
read -r input
printf '%s\n' "$PWD" "$PATH" "$NIX_CONFIG" "$NIX_REMOTE" "$input"
printf '<%s>\n' "$@"
echo 'nix diagnostic' >&2
exit 29`)
	args := []string{"nix", "build", "--offline", "--option", "substituters", "", "./flake path#one"}
	want := f.root + "\n" + f.bin + "\nsandbox = true\nsubstitute = true\ndaemon\nstdin payload\n<build>\n<--offline>\n<--option>\n<substituters>\n<>\n<./flake path#one>\n"
	for _, flags := range [][]string{nil, {"--local"}, {"--no-cache"}, {"--trace=json"}} {
		out, diag := f.run(29, append(flags, args...)...)
		if len(flags) > 0 && flags[0] == "--trace=json" {
			var e event
			var line string
			line, diag, _ = strings.Cut(diag, "\n")
			if err := json.Unmarshal([]byte(line), &e); err != nil || e.Event != "pass" || e.Command != "nix" || e.Reason == "" {
				t.Fatalf("missing Nix delegation: %q", line)
			}
		}
		if out != want || diag != "nix diagnostic\n" {
			t.Fatalf("Nix delegation changed streams: %q %q", out, diag)
		}
	}
	if _, err := os.Stat(f.cache); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("launcher created a cache")
	}
	f.tool("nix", `kill -TERM "$$"`)
	cmd := exec.CommandContext(t.Context(), f.exe, "nix", "build")
	cmd.Env = f.env
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatalf("lost Nix termination signal: %v", err)
	}
}

func TestNixLaunchErrors(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if code, ok := runTool(t.Context(), options{}, "nix", nil); !ok || code != 127 {
		t.Fatalf("missing Nix returned %d", code)
	}
	if err := os.WriteFile(filepath.Join(dir, "nix"), []byte("invalid command format"), 0700); err != nil {
		t.Fatal(err)
	}
	if code := runNix(options{}, nil); code != 126 {
		t.Fatalf("unusable Nix returned %d", code)
	}
}
