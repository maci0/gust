package app

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gust/internal/store"
)

func TestCacheCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	t.Setenv("GUST_CACHE_DIR", dir)
	run := func(want int, args ...string) cacheReport {
		t.Helper()
		var out, diag bytes.Buffer
		if got := cacheCommand(append(args, "--json"), &out, &diag); got != want {
			t.Fatalf("%q returned %d: %s", args, got, diag.String())
		}
		var r cacheReport
		if want != 2 && json.Unmarshal(out.Bytes(), &r) != nil {
			t.Fatalf("invalid JSON %q", out.String())
		}
		return r
	}
	if r := run(0); r.Path != dir || r.Bytes != 0 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("inspection created a cache")
	}
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := store.File{Path: "out", Hash: store.Sum([]byte("output")), Size: 6}
	if err := s.Put(f, strings.NewReader("output")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.Sum([]byte("key")), store.Result{Reply: []byte("r"), Files: []store.File{f}}); err != nil {
		t.Fatal(err)
	}
	if r := run(0, "stats"); r.Actions != 1 || r.Blobs != 1 {
		t.Fatalf("%+v", r)
	}
	if r := run(0, "prune", "--max-size", "1G"); r.Actions != 1 || *r.Removed != 0 {
		t.Fatalf("%+v", r)
	}
	if err := os.WriteFile(s.Blob(f.Hash), []byte("OUTPUT"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := run(1, "verify"); *r.Damaged != 2 || r.Actions != 0 {
		t.Fatalf("%+v", r)
	}
	run(0, "verify")
	run(0, "clear")
	for _, args := range [][]string{{"prune"}, {"clear", "--max-size", "1"}, {"prune", "--max-size", "-1"}, {"prune", "--max-size", "9999999T"}, {"other"}, {"stats", "extra"}} {
		run(2, args...)
	}
}

func TestSizes(t *testing.T) {
	for text, want := range map[string]int64{"0": 0, "512": 512, "2K": 2048, "3m": 3 << 20, "10G": 10 << 30, "1T": 1 << 40} {
		if got, err := parseSize(text); err != nil || got != want {
			t.Errorf("%s = %d %v", text, got, err)
		}
	}
	for _, text := range []string{"", "G", "1.5G", "1GB", "-1", "4611686018427387905"} {
		if _, err := parseSize(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	if formatSize(1023) != "1023 B" || formatSize(1536) != "1.5 KiB" {
		t.Error("unexpected formatting")
	}
}

func TestDoctor(t *testing.T) {
	bin := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GUST_CACHE_DIR", t.TempDir())
	t.Setenv("GUST_CONFIG", filepath.Join(t.TempDir(), "workers.json"))
	for _, name := range []string{"GUST_ZIG", "GUST_WORKERS", "GUST_VIA", "GUST_SORTIE", "GUST_WORKER_BIN"} {
		t.Setenv(name, "")
	}
	run := func(want int) map[string]finding {
		t.Helper()
		var out, diag bytes.Buffer
		if got := doctor(t.Context(), options{}, []string{"--json"}, "1.2.3", "abc", &out, &diag); got != want {
			t.Fatalf("status %d: %s%s", got, out.String(), diag.String())
		}
		var d diagnosis
		if err := json.Unmarshal(out.Bytes(), &d); err != nil || d.Healthy != (want == 0) {
			t.Fatal(out.String(), err)
		}
		found := map[string]finding{}
		for _, c := range d.Checks {
			found[c.Name] = c
			if c.Status == "problem" && c.Fix == "" {
				t.Errorf("no next step for %+v", c)
			}
		}
		return found
	}
	if got := run(0); got["zig"].Status != "info" || got["workers"].Status != "info" || got["ccache"].Status != "info" {
		t.Fatalf("missing optional tools: %+v", got)
	}
	put("zig", "echo 0.17.1")
	put("ccache", "exit 9")
	if got := run(0); got["zig"].Status != "ok" || got["ccache"].Status != "ok" {
		t.Fatalf("%+v", got)
	}
	put("zig", "echo 0.99.0")
	if got := run(0); got["zig"].Status != "info" || !strings.Contains(got["zig"].Fix, "not cached") {
		t.Fatalf("%+v", got)
	}
	put("zig", "exit 1")
	if got := run(1); got["zig"].Status != "problem" {
		t.Fatalf("%+v", got)
	}
	put("zig", "echo 0.16.0")
	t.Setenv("GUST_WORKERS", "gust-1")
	if got := run(1); got["workers"].Status != "problem" || !strings.Contains(got["workers"].Detail, "Sortie") {
		t.Fatalf("%+v", got)
	}
	// A diagnosis must never open a session. This stand-in records any use.
	put("sortie", "echo contacted > \""+bin+"/contacted\"")
	t.Setenv("GUST_WORKER_BIN", filepath.Join(bin, "zig"))
	if got := run(1); !strings.HasPrefix(got["workers"].Detail, "gust-1: ") {
		t.Fatalf("accepted an invalid worker executable: %+v", got)
	}
	t.Setenv("GUST_WORKERS", "other-machine")
	run(1)
	if _, err := os.Stat(filepath.Join(bin, "contacted")); !os.IsNotExist(err) {
		t.Fatal("doctor contacted a worker")
	}
	t.Setenv("GUST_WORKERS", "off")
	blocked := filepath.Join(bin, "file")
	if err := os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_CACHE_DIR", blocked)
	if got := run(1); got["cache"].Status != "problem" {
		t.Fatalf("%+v", got)
	}
}

// Help, dispatch and completion must describe the same commands.
func TestCommandTable(t *testing.T) {
	names := commandNames(all)
	for _, m := range regexp.MustCompile(`(?m)^  gust (?:\[options\] )?([a-z]+)`).FindAllStringSubmatch(strings.SplitN(help, "TOOLS", 2)[0], -1) {
		if m[1] != "compiler" && !slices.Contains(names, m[1]) {
			t.Errorf("%s is missing from completion", m[1])
		}
	}
	source, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	dispatch := strings.SplitN(string(source), "switch args[0] {\n	case \"version\"", 2)[1]
	dispatch = "\"version\"" + strings.SplitN(dispatch, "default:", 2)[0]
	for _, c := range commands {
		if c.name != "help" && !strings.Contains(dispatch, `"`+c.name+`"`) {
			t.Errorf("%s has no handler", c.name)
		}
		if !strings.Contains(help, c.name) || strings.ContainsAny(c.about, `'":\`) {
			t.Errorf("%s needs help text and a plain description", c.name)
		}
	}
	for _, option := range globalOptions {
		if !strings.Contains(string(source), `"`+strings.TrimSuffix(option, "=")+`"`) {
			t.Errorf("%s is not an option", option)
		}
	}
}

func TestCompletion(t *testing.T) {
	script := func(shell string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if completion([]string{shell}, &out, &diag) != 0 {
			t.Fatal(diag.String())
		}
		path := filepath.Join(t.TempDir(), "gust."+shell)
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if completion([]string{"tcsh"}, &bytes.Buffer{}, &bytes.Buffer{}) != 2 {
		t.Fatal("accepted an unknown shell")
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		path := script(shell)
		exe, err := exec.LookPath(shell)
		if err != nil {
			t.Logf("%s is not installed, syntax not checked", shell)
			continue
		}
		if out, err := exec.Command(exe, "-n", path).CombinedOutput(); err != nil {
			t.Errorf("%s: %s", shell, out)
		}
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	for _, tc := range []struct{ line, want string }{
		{"gust wor", "workers"},
		{"gust --loc", "--local"},
		{"gust --trace zi", "zig"},
		{"gust cache pr", "prune"},
		{"gust --local workers ch", "check"},
		{"gust completion f", "fish"},
	} {
		words := strings.Fields(tc.line)
		cmd := exec.Command(bash, "--norc", "-c", `source "$1"; shift; COMP_WORDS=("$@"); COMP_CWORD=$(( $# - 1 )); _gust; echo "${COMPREPLY[*]}"`, "test", script("bash"))
		cmd.Args = append(cmd.Args, words...)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%q completed to %q: %v", tc.line, out, err)
		}
	}
	if fish, err := exec.LookPath("fish"); err == nil {
		out, err := exec.Command(fish, "--no-config", "-c", `source $argv[1]; complete -C "gust cache pr"; complete -C "gust work"`, script("fish")).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "prune") || !strings.Contains(string(out), "workers") {
			t.Errorf("fish: %q %v", out, err)
		}
	}
}
