package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAssertEqualDetectsDifference(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	c := filepath.Join(dir, "c")
	for path, body := range map[string]string{a: "same", b: "same", c: "diff"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config{}
	if err := cfg.assertEqual("match", a, b); err != nil {
		t.Fatalf("unexpected mismatch: %v", err)
	}
	err := cfg.assertEqual("mismatch", a, c)
	if err == nil || !strings.Contains(err.Error(), "outputs differ") {
		t.Fatalf("expected mismatch error, got %v", err)
	}
}

func TestParseEventsAndActionKey(t *testing.T) {
	stderr := []byte("gust: info\n{\"event\":\"local\",\"key\":\"abc123\"}\n{\"event\":\"summary\",\"hits\":0,\"local\":1}\n")
	events, err := parseEvents(stderr)
	if err != nil {
		t.Fatal(err)
	}
	key, err := actionKey(events, "local")
	if err != nil || key != "abc123" {
		t.Fatalf("got (%q, %v)", key, err)
	}
	if _, err := actionKey(events, "hit"); err == nil {
		t.Fatal("expected error for missing hit event")
	}
	if _, err := parseEvents([]byte("{not-json}\n")); err == nil {
		t.Fatal("expected error for malformed JSON event")
	}
}

func TestHeadlessAndFlagGuards(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--all-targets"}, &out); err == nil || !strings.Contains(err.Error(), "--self") {
		t.Fatalf("expected --self requirement error, got %v", err)
	}
	t.Setenv("DISPLAY", ":0")
	if err := run([]string{}, &out); err == nil || !strings.Contains(err.Error(), "headless") {
		t.Fatalf("expected headless error, got %v", err)
	}
}

func TestBaseEnvKeepsRustToolchain(t *testing.T) {
	t.Setenv("HOME", "/real")
	for set, want := range map[string]string{"": "RUSTUP_HOME=/real/.rustup", "/other": "RUSTUP_HOME=/other"} {
		t.Setenv("RUSTUP_HOME", set)
		if env := baseEnv("/new", "/cache", "/zig", "UTC", "C"); !slices.Contains(env, want) || !slices.Contains(env, "HOME=/new") {
			t.Errorf("RUSTUP_HOME=%q gives %q", set, env)
		}
	}
}
