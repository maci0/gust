package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type counters struct{ hits, misses int }

func parseCStats(data []byte) (counters, error) {
	values := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		n, err := strconv.Atoi(fields[1])
		if err == nil {
			values[fields[0]] = n
		}
	}
	for _, name := range []string{"direct_cache_hit", "preprocessed_cache_hit", "cache_miss"} {
		if _, ok := values[name]; !ok {
			return counters{}, fmt.Errorf("missing ccache counter %s", name)
		}
	}
	return counters{values["direct_cache_hit"] + values["preprocessed_cache_hit"], values["cache_miss"]}, nil
}

func parseRustStats(data []byte) (counters, error) {
	type counts struct {
		Counts map[string]int `json:"counts"`
	}
	var result struct {
		Stats struct {
			Hits   counts `json:"cache_hits"`
			Misses counts `json:"cache_misses"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return counters{}, err
	}
	hits, misses := result.Stats.Hits.Counts, result.Stats.Misses.Counts
	if hits == nil || misses == nil {
		return counters{}, errors.New("missing sccache counters")
	}
	return counters{hits["Rust"], misses["Rust"]}, nil
}

func (f *fixture) stats() (counters, error) {
	if !f.installed {
		return counters{}, nil
	}
	flags, parser := []string{"--print-stats"}, parseCStats
	if f.tool == "cargo" {
		flags, parser = []string{"--show-stats", "--stats-format", "json"}, parseRustStats
	}
	data, _, err := f.exec(f.wrapper, flags, nil)
	if err != nil {
		return counters{}, err
	}
	return parser(data)
}

func (f *fixture) run(v int, warm bool) (sample, error) {
	s := sample{Mode: "recording", Tool: f.tool, Variant: names[v], Actions: len(f.outputs), Jobs: 1}
	if f.tool == "make" {
		s.Jobs = f.jobs
	}
	if f.installed {
		s.Mode = "installed"
	}
	// Remove outputs outside the timed section so a stale object or a fresh
	// Cargo target never masquerades as a fast compilation.
	if f.installed && f.tool == "cargo" {
		if err := os.RemoveAll(filepath.Join(f.dir, "target")); err != nil {
			return s, err
		}
	} else {
		for _, name := range f.outputs {
			if err := os.Remove(filepath.Join(f.dir, name)); err != nil && !os.IsNotExist(err) {
				return s, err
			}
		}
	}
	before, err := f.stats()
	if err != nil {
		return s, err
	}
	output, elapsed, err := f.exec(f.command(v, warm))
	if err != nil {
		return s, err
	}
	s.Wall = elapsed.Microseconds()
	if warm && v != 0 {
		token := "ccache"
		if f.tool == "cargo" {
			token = "sccache"
		}
		if !bytes.Contains(output, []byte("gust:")) || !bytes.Contains(output, []byte(token)) {
			return s, fmt.Errorf("missing %s trace: %s", token, output)
		}
		if f.requireZig && v == 2 && !bytes.Contains(output, []byte("[Zig shim]")) &&
			!(f.tool == "cargo" && bytes.Contains(output, []byte("/gust-rustc "))) {
			return s, fmt.Errorf("missing candidate Zig shim trace: %s", output)
		}
	}
	after, err := f.stats()
	if err != nil {
		return s, err
	}
	if f.installed {
		s.Hits = after.hits - before.hits
		misses := after.misses - before.misses
		want := s.Actions
		if warm && v == 0 {
			want = 0
		}
		if s.Hits != want || misses != s.Actions-want {
			return s, fmt.Errorf("got %d hits and %d misses, expected %d hits and %d misses", s.Hits, misses, want, s.Actions-want)
		}
	}
	return s, f.verifyOutputs()
}
