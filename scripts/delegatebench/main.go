// Command delegatebench compares Gust launchers using identical build actions.
// It never provisions workers. An installed run uses private local caches.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
)

const usage = `USAGE
  delegatebench --baseline PATH --candidate PATH [options]
  delegatebench --analyze FILE

OPTIONS
  --installed     Use real ccache, Cargo and sccache
  --require-zig   Require candidate Zig shim evidence at warm-up
  --only NAME     Run make or cargo (default both)
  --rounds N      Samples per variant (default 24)
  --units N       C/C++ actions and recording Rust actions (default 32)
  --jobs N        Parallel Make jobs (default 4)
  --work DIR      Parent of the temporary fixture (default .scratch)
  --out FILE      Save verified JSON lines to a new file
  --analyze FILE  Check saved rounds and repeat the comparison offline

MODES
  recording       Real Make, simulated Cargo and argument recorders
  installed       Warm C/C++ hits and one offline Rust library hit per run

VARIANTS
  direct          Configure the cache directly, without Gust
  baseline        Delegate through the baseline Gust
  candidate       Delegate through the candidate Gust

EXAMPLES
  delegatebench --baseline bin/gust-v0.3.0 --candidate bin/gust --require-zig
  delegatebench --analyze docs/reports/delegate-installed.jsonl
`

type config struct {
	baseline, candidate, only, work, out string
	analyze                              string
	rounds, units, jobs                  int
	installed, requireZig                bool
}

type sample struct {
	Mode     string `json:"mode"`
	Tool     string `json:"tool"`
	Variant  string `json:"variant"`
	Round    int    `json:"round"`
	Position int    `json:"position"`
	Actions  int    `json:"actions"`
	Jobs     int    `json:"jobs"`
	Hits     int    `json:"hits"`
	Wall     int64  `json:"wall_us"`
}

var names = [3]string{"direct", "baseline", "candidate"}

// Each consecutive pair reverses order. Each six-round block visits every
// permutation and places each variant in each position twice.
var order = [6][3]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}, {0, 2, 1}, {2, 0, 1}, {1, 0, 2}}

func (c *config) validate() error {
	if c.rounds < 1 || c.rounds > 1024 || c.jobs < 1 || c.jobs > 128 || c.units < 1 || c.units > 1024 || (c.only != "cargo" && c.units%2 != 0) {
		return errors.New("expected 1–1024 rounds, 1–128 jobs and 1–1024 units (even for Make)")
	}
	if c.only != "" && c.only != "make" && c.only != "cargo" {
		return errors.New("--only accepts make or cargo")
	}
	for _, p := range []*string{&c.baseline, &c.candidate} {
		abs, err := filepath.Abs(*p)
		if err != nil {
			return err
		}
		st, err := os.Stat(abs)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			return errors.New("both --baseline and --candidate must name executable files")
		}
		*p = abs
	}
	return nil
}

func measure(c config, tool string) (_ []sample, err error) {
	f, err := prepare(c, tool)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.close()) }()
	if err := f.start(); err != nil {
		return nil, err
	}
	var rows []sample
	for r := -1; r < c.rounds; r++ {
		for position, v := range order[max(0, r)%len(order)] {
			s, err := f.run(v, r < 0)
			if err != nil {
				return nil, fmt.Errorf("%s %s round %d: %w", tool, names[v], r, err)
			}
			if r >= 0 {
				s.Round, s.Position = r, position
				rows = append(rows, s)
			}
		}
	}
	return rows, nil
}

func median(v []float64) float64 {
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

type summary struct {
	p50, p95, delta float64
	faster, tied    int
}

func summarize(rows []sample) [3]summary {
	var series [3][]float64
	for _, s := range rows {
		v := slices.Index(names[:], s.Variant)
		series[v] = append(series[v], float64(s.Wall)/1000)
	}
	var results [3]summary
	for v := range names {
		times := slices.Clone(series[v])
		var diffs []float64
		for i, t := range times {
			diffs = append(diffs, t-series[1][i])
			if t < series[1][i] {
				results[v].faster++
			} else if t == series[1][i] {
				results[v].tied++
			}
		}
		results[v].p50 = median(times)
		results[v].p95 = times[int(math.Ceil(.95*float64(len(times))))-1]
		results[v].delta = median(diffs)
	}
	return results
}

func report(w io.Writer, rows []sample) {
	first := rows[0]
	fmt.Fprintf(w, "\nVERIFIED   %s   %s   %d actions/run   parallelism %d\n", first.Mode, first.Tool, first.Actions, first.Jobs)
	if first.Mode == "recording" {
		fmt.Fprintln(w, "  Argument recording only. No compiler or cache work.")
	} else {
		fmt.Fprintln(w, "  Warm cache hits and matching build artifacts checked on every run.")
	}
	fmt.Fprintln(w, "  Times include the driver and dispatch. P95 uses nearest rank.")
	fmt.Fprintln(w, "  Delta is the median paired difference within each round.")
	fmt.Fprintf(w, "%-11s %7s %10s %10s %18s\n", "VARIANT", "SAMPLES", "P50 ms", "P95 ms", "vs baseline ms")
	stats := summarize(rows)
	n := len(rows) / len(names)
	for v, s := range stats {
		fmt.Fprintf(w, "%-11s %7d %10.3f %10.3f %+18.3f\n", names[v], n, s.p50, s.p95, s.delta)
	}
	fmt.Fprintf(w, "  Candidate faster in %d of %d paired rounds, %d tied.\n", stats[2].faster, n, stats[2].tied)
}

// Saved rows follow trial order. Reject mixed workloads and incomplete
// blocks before calculating paired differences.
func analyze(in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	groups := map[string][]sample{}
	for line := 1; ; line++ {
		var s sample
		if err := dec.Decode(&s); err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("row %d: %w", line, err)
		}
		group := groups[s.Tool]
		r, p := len(group)/3, len(group)%3
		if (s.Tool != "make" && s.Tool != "cargo") || s.Round != r || s.Position != p || s.Variant != names[order[r%len(order)][p]] || s.Wall <= 0 || s.Actions < 1 || s.Jobs < 1 {
			return fmt.Errorf("row %d: invalid or out-of-order sample", line)
		}
		if (s.Mode != "installed" && s.Mode != "recording") || (s.Mode == "installed" && s.Hits != s.Actions) || (s.Mode == "recording" && s.Hits != 0) {
			return fmt.Errorf("row %d: inconsistent cache counts", line)
		}
		if len(group) > 0 && (group[0].Actions != s.Actions || group[0].Jobs != s.Jobs || group[0].Mode != s.Mode) {
			return fmt.Errorf("row %d: workload changed", line)
		}
		groups[s.Tool] = append(group, s)
	}
	if len(groups) == 0 {
		return errors.New("no samples")
	}
	for tool, group := range groups {
		if len(group)%3 != 0 {
			return fmt.Errorf("incomplete %s round", tool)
		}
	}
	if len(groups) == 2 && (len(groups["make"]) != len(groups["cargo"]) || groups["make"][0].Mode != groups["cargo"][0].Mode) {
		return errors.New("mismatched tool runs")
	}
	for _, tool := range []string{"make", "cargo"} {
		if group := groups[tool]; len(group) > 0 {
			report(out, group)
		}
	}
	return nil
}

func run(c config, out io.Writer) error {
	if c.analyze != "" {
		file, err := os.Open(c.analyze)
		if err != nil {
			return err
		}
		defer file.Close()
		return analyze(file, out)
	}
	if err := c.validate(); err != nil {
		return err
	}
	var rows []sample
	for _, tool := range []string{"make", "cargo"} {
		if c.only != "" && tool != c.only {
			continue
		}
		data, err := measure(c, tool)
		if err != nil {
			return err
		}
		rows = append(rows, data...)
		report(out, data)
	}
	if c.out == "" {
		return nil
	}
	file, err := os.OpenFile(c.out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(file)
	for _, s := range rows {
		if err := enc.Encode(s); err != nil {
			file.Close()
			os.Remove(c.out)
			return err
		}
	}
	return file.Close()
}

func main() {
	var c config
	flag.Usage = func() { fmt.Fprint(flag.CommandLine.Output(), usage) }
	flag.StringVar(&c.baseline, "baseline", "", "baseline Gust executable")
	flag.StringVar(&c.candidate, "candidate", "", "candidate Gust executable")
	flag.StringVar(&c.work, "work", ".scratch", "fixture parent")
	flag.StringVar(&c.only, "only", "", "tool")
	flag.StringVar(&c.out, "out", "", "JSONL file")
	flag.StringVar(&c.analyze, "analyze", "", "saved JSONL file")
	flag.BoolVar(&c.installed, "installed", false, "use installed caches")
	flag.BoolVar(&c.requireZig, "require-zig", false, "require candidate Zig shim")
	flag.IntVar(&c.rounds, "rounds", 24, "samples per variant")
	flag.IntVar(&c.units, "units", 32, "actions")
	flag.IntVar(&c.jobs, "jobs", 4, "jobs")
	flag.Parse()
	if flag.NArg() != 0 || (c.analyze != "" && flag.NFlag() != 1) {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(c, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "delegatebench:", err)
		os.Exit(1)
	}
}
