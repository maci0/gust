package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCompilerCacheIsolation(t *testing.T) {
	t.Setenv("ZIG_LOCAL_CACHE_DIR", "inherited-local")
	t.Setenv("ZIG_GLOBAL_CACHE_DIR", "inherited-global")
	for _, route := range []string{"plain-4", "none", "none@old", "remote", "auto"} {
		b := bench{gust: "gust", baseline: "older", zig: "zig"}
		root := t.TempDir()
		environment := func() []string {
			return b.command(t.Context(), route, filepath.Join(root, "project"), filepath.Join(root, "cache")).Environ()
		}
		env := environment()
		if !slices.Contains(env, "ZIG_LOCAL_CACHE_DIR=inherited-local") || !slices.Contains(env, "ZIG_GLOBAL_CACHE_DIR=inherited-global") {
			t.Fatal("default cache behavior changed", route)
		}
		b.freshGlobal = true
		entries := environment()
		want := "ZIG_GLOBAL_CACHE_DIR=" + filepath.Join(root, "zig-global")
		if !slices.Contains(entries, want) || slices.ContainsFunc(entries, func(v string) bool {
			return strings.HasPrefix(v, "ZIG_LOCAL_CACHE_DIR=") || v == "ZIG_GLOBAL_CACHE_DIR=inherited-global"
		}) {
			t.Fatal("compiler cache not isolated", route)
		}
	}
}

func TestFreshGlobalPerRound(t *testing.T) {
	zig := filepath.Join(t.TempDir(), "zig")
	if err := os.WriteFile(zig, []byte(`#!/bin/sh
set -eu
test -z "${ZIG_LOCAL_CACHE_DIR+x}"
test "$ZIG_GLOBAL_CACHE_DIR" = "$(dirname "$PWD")/zig-global"
mkdir "$ZIG_GLOBAL_CACHE_DIR"
mkdir -p zig-out/bin
nonce=$(sed -n 's/.*name\\":\\"\([^"]*\)\\",\\"value.*/\1/p' src/part0.zig)
printf '#!/bin/sh\necho "%s 1"\n' "$nonce" > zig-out/bin/part0
chmod +x zig-out/bin/part0
`), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"--zig", zig, "--fresh-global", "--routes", "plain", "--parts", "1", "--rounds", "2"}
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), "cold") {
		t.Fatalf("fresh compiler cache: %v, %s", err, out.String())
	}
}

func TestRoutes(t *testing.T) {
	for route, want := range map[string]struct {
		args, env []string
	}{
		"none-8":     {[]string{"--local", "-j8"}, nil},
		"plain-2":    {[]string{"real-zig", "build", "-j2"}, nil},
		"auto-4@old": {[]string{"older"}, []string{"GUST_LOCAL_JOBS=4"}},
		"auto-3":     {nil, []string{"GUST_ROUTE=auto", "GUST_LOCAL_JOBS=3"}},
		"remote":     {nil, []string{"GUST_ROUTE=remote", "GUST_LOCAL_JOBS="}},
	} {
		cmd := bench{gust: "gust", baseline: "older", zig: "real-zig"}.command(t.Context(), route, t.TempDir(), "cache")
		for _, v := range want.args {
			if !slices.Contains(cmd.Args, v) {
				t.Errorf("%s misses %s: %q", route, v, cmd.Args)
			}
		}
		for _, v := range want.env {
			if !slices.Contains(cmd.Env, v) {
				t.Errorf("%s misses %s", route, v)
			}
		}
	}
	for _, route := range []string{"", "local", "auto-0", "auto-x", "remote;id", "auto@new"} {
		if routePattern.MatchString(route) {
			t.Errorf("accepted %q", route)
		}
	}
}

func TestCountRejectsIncompleteWork(t *testing.T) {
	r := result{Parts: 3}
	good := "note\n{\"event\":\"hit\"}\n{\"event\":\"local\"}\n{\"event\":\"remote\",\"received_bytes\":7}\n{\"event\":\"summary\"}\n"
	if err := count([]byte(good), &r, 1); err != nil || r.Local != 1 || r.Remote != 1 || r.Received != 7 {
		t.Fatal(r, err)
	}
	for _, bad := range []string{`{"event":"local"}`, `{"event":"hit"}`, `{"event":"remote","cached":true}`} {
		if count([]byte(bad), &result{Parts: 2}, 0) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestMedian(t *testing.T) {
	if median([]int64{9, 1, 3}) != 3 || median([]int64{4, 2}) != 3 {
		t.Fatal("wrong median")
	}
}

func TestWorkerReservationCounts(t *testing.T) {
	const local = `{"event":"local"}` + "\n"
	const none = `{"event":"summary","workers_requested":0}`
	for _, tc := range []struct {
		events string
		want   int
		fail   bool
	}{
		{local + `{"event":"summary"}`, -1, false},
		{local + none, 0, false},
		{local + `{"event":"summary","workers_requested":3}`, 3, false},
		{local + `{"event":"summary","workers_requested":-1}`, 0, true},
		{`{"event":"remote"}` + "\n" + none, 0, true},
		{`{"event":"retry"}` + "\n" + local + none, 0, true},
	} {
		r := result{Parts: 1}
		if err := count([]byte(tc.events), &r, 0); (err != nil) != tc.fail {
			t.Errorf("trace %s: %v", tc.events, err)
		}
		if !tc.fail && ((r.Requested == nil) != (tc.want == -1) || r.Requested != nil && *r.Requested != tc.want) {
			t.Errorf("wrong reservation count: %s", tc.events)
		}
	}
}
