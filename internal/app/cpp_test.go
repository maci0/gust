package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/fleet"
	"gust/internal/store"
)

func TestCPPDriverTrace(t *testing.T) {
	dir := t.TempDir()
	log, err := os.CreateTemp(dir, "trace")
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stderr
	os.Stderr = log
	defer func() { os.Stderr = prev; log.Close() }()
	b := cppBuild{ctx: t.Context(), local: fleet.NewLocalSlots(1), opts: options{json: true}}
	runs := 0
	local := func(context.Context) (store.Result, error) {
		runs++
		return store.Result{}, nil
	}
	req := rustRequest{Dir: dir, Compiler: "/usr/bin/clang++", Args: []string{"-c", "unit.cc"}, Env: []string{"CCC_OVERRIDE_OPTIONS=+-O3"}}
	b.compile(req, local, nil)
	req.Compiler = filepath.Join(dir, "custom")
	b.compile(req, local, nil)
	if runs != 2 {
		t.Fatal("unexpected local runs", runs)
	}
	tool, err := b.tool("/usr/bin/clang++", "c++")
	if err == nil {
		defer tool.pool.Close()
		tool.pool.Unavailable("gust-fixture", errors.New("offline"))
	}
	if _, err := log.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	events := json.NewDecoder(log)
	check := func(name, command, reason string) {
		t.Helper()
		var e event
		if err := events.Decode(&e); err != nil || e.Event != name || e.Command != command || !strings.Contains(e.Reason, reason) {
			t.Fatal("incorrect compiler event", e, err)
		}
	}
	check("local", "clang", "CCC_OVERRIDE_OPTIONS")
	check("local", "gcc", "system compiler")
	if tool != nil {
		check("unavailable", "clang", "offline")
	}
}
