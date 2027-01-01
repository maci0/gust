package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBitBake(t *testing.T) {
	gust := os.Getenv("GUST_TEST_BITBAKE")
	if gust == "" {
		t.Skip("run make bitbakecheck with BitBake on PATH")
	}
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/bitbake")); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			t.Fatalf("%s missing: %v", path, err)
		}
		return data
	}
	for name, data := range map[string][]byte{"gust": read(gust), "sortie": []byte(workerStandIn)} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(tool string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, args...)
		cmd.Dir, cmd.WaitDelay = root, 5*time.Second
		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "LC_ALL=en_US.UTF-8",
			"BBPATH=" + root, "LAUNCHER_CANARY=never-export", "GUST_WORKERS=off", "SOURCE_DATE_EPOCH=1600000000"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", tool, err, out)
		}
		return out
	}
	object := filepath.Join(root, "value.o")
	run("make", "-j1", "CC=gcc", "CFLAGS=-O2 -DVALUE=42")
	plain := read(object)
	for _, route := range []string{"remote", "hit"} {
		if err := os.Remove(object); err != nil {
			t.Fatal(err)
		}
		log := run(gust, "--trace=json", "bitbake", "-c", "compile", "example")
		if got, err := os.ReadFile(object); !bytes.Contains(log, []byte(`"event":"pass"`)) || err != nil || !bytes.Equal(plain, got) {
			t.Fatalf("%s expected delegated BitBake and plain object bytes: %v\n%s", route, err, log)
		}
		trace := read(filepath.Join(root, "trace"))
		var ev struct{ Command, Name, Event, Worker string }
		if json.Unmarshal(trace, &ev) != nil || ev.Command != "gcc" || ev.Name != "value.c" ||
			ev.Event != route || (route == "remote" && ev.Worker != "gust-gcc-fixture") {
			t.Fatalf("wanted %s from the task, got %s", route, trace)
		}
	}
}
