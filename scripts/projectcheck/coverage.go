package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"gust/scripts/internal/zigcheck"
)

type result struct {
	exit       int
	diagnostic string
	files      map[string][32]byte
}

func (s *suite) invoke(ctx context.Context, p phase, args []string) (result, error) {
	tool := s.zig
	if s.route != "plain" {
		tool = s.gust
		args = append([]string{"--trace=json", "zig"}, args...)
		if s.route == "local" {
			args = append([]string{"--local"}, args...)
		}
	}
	cmd := s.command(ctx, tool, args...)
	start := time.Now()
	b, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}
	var failure *exec.ExitError
	if err != nil && (!p.fail || !errors.As(err, &failure) || failure.ExitCode() <= 0) {
		return result{}, fmt.Errorf("%w\n%s", err, b)
	}
	if p.fail && err == nil {
		return result{}, errors.New("invalid project succeeded")
	}
	ps := cmd.ProcessState
	r := result{exit: ps.ExitCode()}
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.Contains(line, "bad.zig:1:") || strings.Contains(line, "'tests.test.project value' failed") {
			r.diagnostic = line
		}
	}
	if p.test {
		want := "1/1 tests passed"
		if p.fail {
			want = "0/1 tests passed"
		}
		if !strings.Contains(string(b), want) {
			return r, fmt.Errorf("missing %s\n%s", want, b)
		}
	}
	if p.fail && r.diagnostic == "" {
		return r, fmt.Errorf("missing expected diagnostic\n%s", b)
	}
	counts := "   -     -      -    -"
	var tr zigcheck.Trace
	if s.route != "plain" {
		tr, err = zigcheck.Parse(b)
		if err != nil {
			return r, fmt.Errorf("%w\n%s", err, b)
		}
		t := tr.Summary
		counts = fmt.Sprintf("%4d %5d %6d %4d", t.Hits, t.Local, t.Remote, t.Pass)
	}
	u := ps.SysUsage().(*syscall.Rusage)
	fmt.Fprintf(s.out, "%-16s %s %8d %8d %8d %8d %8d\n", p.name, counts, elapsed.Milliseconds(), (ps.UserTime() + ps.SystemTime()).Milliseconds(), u.Maxrss, u.Inblock/2, u.Oublock/2)
	if s.route != "plain" {
		if err := s.coverage(p, tr); err != nil {
			return r, fmt.Errorf("%w\n%s", err, b)
		}
	}
	return r, nil
}

const computed = "computed import or embedded file"

func (s *suite) coverage(p phase, tr zigcheck.Trace) error {
	if len(tr.Retries) > 0 {
		return fmt.Errorf("unexpected retry: %v", tr.Retries)
	}
	if s.version == "0.17.1" && (p.name == "cold" || p.name == "clean" || p.name == "script") {
		wantHit := p.name == "clean"
		if tr.Script == nil || tr.Script.Cached != wantHit || tr.Script.Key == "" {
			return fmt.Errorf("expected build.zig cached=%t, got %+v", wantHit, tr.Script)
		}
	}
	reasons := map[string]string{}
	for _, e := range tr.Passes {
		if _, exists := reasons[e.Name]; exists {
			return fmt.Errorf("duplicate pass-through for %q", e.Name)
		}
		reasons[e.Name] = e.Reason
	}
	names := append(programs(s.size), "generator", "fixed", "dynamic", "capp", "consumer")
	want := map[string]string{"computed": computed}
	switch {
	case p.name == "syntax":
		names = nil
		want = map[string]string{"": "unterminated literal"}
	case p.test:
		names = []string{"unit"}
		want = nil
	case p.cross:
		names = []string{"probe"}
		want = nil
	}
	if !maps.Equal(want, reasons) {
		return fmt.Errorf("expected pass reasons %q, got %q", want, reasons)
	}
	if len(names) != len(tr.Actions) {
		return fmt.Errorf("expected %d compilations, got %v", len(names), slices.Sorted(maps.Keys(tr.Actions)))
	}
	for _, name := range names {
		a := tr.Actions[name]
		route := "hit"
		if slices.Contains(p.misses, name) {
			route = "local"
			if s.route == "worker" && name != "capp" && name != "consumer" {
				route = "remote"
			}
		}
		command := "build-exe"
		switch name {
		case "dynamic", "fixed":
			command = "build-lib"
		case "unit":
			command = "test"
		case "probe":
			command = "build-obj"
		}
		if a.Event != route || a.Command != command || a.Reason != "" {
			return fmt.Errorf("%s: expected %s %s, got %s %s %s", name, route, command, a.Event, a.Command, a.Reason)
		}
		if route == "remote" {
			if !slices.Contains(s.names, a.Worker) || a.Received <= 0 || (!s.live && a.Cached) {
				return fmt.Errorf("%s: unexpected worker reply from %q (cached=%t)", name, a.Worker, a.Cached)
			}
			action := p.name + "/" + name
			if a.Cached {
				s.workerHits[a.Worker]++
				action += "*"
			}
			s.used[a.Worker] = append(s.used[a.Worker], action)
		} else if a.Worker != "" || a.Cached != (route == "hit") {
			return fmt.Errorf("%s: invalid %s result", name, route)
		}
		key := name
		if p.extra && name == "part0" {
			key = "extra"
		}
		// Client links trace a request on a miss and the discovered
		// result on a hit. Compare each against its own previous key.
		clientLink := name == "capp" || name == "consumer"
		if clientLink && route != "hit" {
			key += "-request"
		}
		if route == "hit" {
			if clientLink && p.name == "warm" || name == "consumer" && p.name == "relinked" {
				if a.Key == s.keys[key] {
					return fmt.Errorf("%s: old result key after relink", name)
				}
				s.keys[key] = a.Key
			}
			if a.Key != s.keys[key] {
				return fmt.Errorf("%s: hit used a different key", name)
			}
		} else {
			if a.Key == s.keys[key] || (key == "extra" && a.Key == s.keys[name]) {
				return fmt.Errorf("%s: unchanged key after edit", name)
			}
			s.keys[key] = a.Key
		}
	}
	if p.name == "clean" {
		n := len(names)
		fmt.Fprintf(s.out, "\n  Cache coverage  %d/%d (%.2f%%)\n", tr.Summary.Hits, n+len(reasons), 100*float64(tr.Summary.Hits)/float64(n+len(reasons)))
		for _, name := range slices.Sorted(maps.Keys(reasons)) {
			fmt.Fprintf(s.out, "  %-16s%s\n", name, reasons[name])
		}
		fmt.Fprintln(s.out)
	}
	return nil
}

func (s *suite) compare(name string, r result) error {
	if _, exists := s.reference[name]; s.route == "plain" && !exists {
		s.reference[name] = r
		if name != "clean" && name != "warm" {
			return nil
		}
		name = "cold"
	}
	ref, ok := s.reference[name]
	if !ok || r.exit != ref.exit || r.diagnostic != ref.diagnostic {
		return fmt.Errorf("exit %d, diagnostic %q, expected %d %q", r.exit, r.diagnostic, ref.exit, ref.diagnostic)
	}
	if !maps.Equal(ref.files, r.files) {
		for _, k := range slices.Sorted(maps.Keys(ref.files)) {
			if r.files[k] != ref.files[k] {
				return fmt.Errorf("%s differs from plain Zig: %x vs %x", k, r.files[k], ref.files[k])
			}
		}
		return errors.New("unexpected output files")
	}
	return nil
}
