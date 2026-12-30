package main

import (
	"slices"
	"testing"
)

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
