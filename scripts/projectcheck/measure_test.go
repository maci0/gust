package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"gust/scripts/internal/zigcheck"
)

var measureBin = flag.String("measure-gust", "", "Gust to benchmark")
var measureLog = flag.String("measure-log", "", "append sanitized per-phase measurements")
var measureSide = flag.String("measure-side", "", "baseline or candidate")
var measureFirst = flag.Int("measure-first", 1, "first numbered trial")
var measureLast = flag.Int("measure-last", 100, "last numbered trial")
var measureLive = flag.Bool("measure-live", false, "use four enrolled Sortie workers")
var measureRemote = flag.Bool("measure-remote", false, "measure the separate live remote route")
var measureSmall = flag.Bool("measure-small-control", false, "reproduce the eight-program live control without requiring distribution")

type observation struct {
	Trial                                                                           int
	Seed                                                                            uint64
	Phase                                                                           string
	ClientHits, WorkerHits, RemoteCompiles, LocalCompiles, Passes, Retries, Workers int
	Sent, Received, WireSent, WireReceived                                          int64
	DirectoryRequests                                                               int64 `json:"directory_requests"`
	DirectorySent                                                                   int64 `json:"directory_sent_bytes"`
	DirectoryReceived                                                               int64 `json:"directory_received_bytes"`
	Lookups                                                                         int64 `json:"result_lookups"`
	Fetches                                                                         int64 `json:"result_fetches"`
	Stale                                                                           int64 `json:"result_misses"`
	Found                                                                           int64 `json:"result_hits"`
	Requested                                                                       int64 `json:"workers_requested"`
	WallUS, CPUUS, PeakKiB, InBlocks, OutBlocks                                     int64
	Automatic                                                                       *automaticEvidence `json:"automatic,omitempty"`
}

func trialSeed(i int, candidate bool) uint64 {
	n := 70000000 + 194*i
	if (i%2 == 1) == candidate {
		n += 97
	}
	return uint64(n)
}

func resourceSample(i int, seed uint64, name string, elapsed time.Duration, ps *os.ProcessState) observation {
	u := ps.SysUsage().(*syscall.Rusage)
	return observation{Trial: i, Seed: seed, Phase: name, WallUS: elapsed.Microseconds(), CPUUS: (ps.UserTime() + ps.SystemTime()).Microseconds(), PeakKiB: u.Maxrss, InBlocks: u.Inblock, OutBlocks: u.Oublock}
}

func (o *observation) count(raw []byte, names []string) error {
	trace, err := zigcheck.Parse(raw)
	if err != nil {
		return err
	}
	// Parse a nullable cache flag separately. A missing flag must never
	// become evidence of a new compilation through Go's false zero value.
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("{")) {
			continue
		}
		var e struct {
			Event     string
			Cached    *bool
			Requested int64 `json:"workers_requested"`
			Sent      int64 `json:"directory_sent_bytes"`
			Received  int64 `json:"directory_received_bytes"`
		}
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("invalid measurement event: %w", err)
		}
		switch e.Event {
		case "remote":
			if e.Cached == nil {
				return fmt.Errorf("remote action missing explicit cache status")
			}
		case "summary":
			o.Requested, o.DirectorySent, o.DirectoryReceived = e.Requested, e.Sent, e.Received
		}
	}
	sum := trace.Summary
	o.DirectoryRequests, o.Lookups, o.Fetches, o.Stale, o.Found = sum.Directory, sum.Lookups, sum.Fetches, sum.Misses, sum.Found
	o.Passes, o.Retries = len(trace.Passes), len(trace.Retries)
	o.ClientHits, o.LocalCompiles = trace.Summary.Hits, trace.Summary.Local
	workers := map[string]bool{}
	var discovered int64
	for _, a := range trace.Actions {
		if a.Event != "remote" {
			if a.Worker != "" || a.Discovered || a.Cached != (a.Event == "hit") {
				return fmt.Errorf("invalid client result")
			}
			continue
		}
		if a.Discovered {
			if !a.Cached {
				return fmt.Errorf("discovery cannot report an uncached result")
			}
			discovered++
		}
		if a.Received <= 0 || a.Sent < 0 || a.WireSent < 0 || a.WireReceived < 0 {
			return fmt.Errorf("invalid worker transfer")
		}
		position := slices.Index(names, a.Worker)
		if position < 0 {
			return fmt.Errorf("unregistered worker result")
		}
		if o.Automatic != nil {
			if position >= len(o.Automatic.Compiles) {
				return fmt.Errorf("unexpected fifth VM")
			}
			if a.Cached {
				o.Automatic.Hits[position]++
			} else {
				o.Automatic.Compiles[position]++
			}
		}
		workers[a.Worker] = true
		if a.Cached {
			o.WorkerHits++
		} else {
			o.RemoteCompiles++
		}
		o.Sent += a.Sent
		o.Received += a.Received
		o.WireSent += a.WireSent
		o.WireReceived += a.WireReceived
	}
	o.Workers = len(workers)
	if o.Found != discovered || o.Requested < int64(o.Workers) || o.Requested > int64(len(names)) {
		return fmt.Errorf("discovery or reservation summary disagrees with completed actions")
	}
	return nil
}

func TestComparisonSeeds(t *testing.T) {
	seen := map[uint64]bool{}
	for i := 1; i <= 100; i++ {
		a, b := trialSeed(i, false), trialSeed(i, true)
		if a == b || a%97 != b%97 || seen[a] || seen[b] || len(part(0, a, false)) != len(part(0, b, false)) {
			t.Fatal(i)
		}
		seen[a], seen[b] = true, true
	}
}

func checkControl(live, remote, small bool) error {
	if live && !remote && !small {
		return fmt.Errorf("use TestAutomaticDistribution for automatic distribution or -measure-small-control for the eight-program control")
	}
	if !live && (remote || small) || remote && small {
		return fmt.Errorf("choose exactly one live control, -measure-small-control or -measure-remote")
	}
	return nil
}

// TestCacheComparison reproduces the fixed eight-program controls only.
func TestCacheComparison(t *testing.T) {
	if err := checkControl(*measureLive, *measureRemote, *measureSmall); err != nil {
		t.Fatal(err)
	}
	if *measureBin == "" {
		if *measureLive || *measureLog != "" || *measureSide != "" {
			t.Fatal("measurement binary required")
		}
		t.Skip("opt in with a binary and an output file")
	}
	if *studyRoot != "" || *pilotsOnly || *measureLog == "" || (*measureSide != "baseline" && *measureSide != "candidate") || *measureFirst < 1 || *measureLast > 100 || *measureFirst > *measureLast {
		t.Fatal("invalid measurement request")
	}
	measureTrials(t, *measureBin, *measureLog, *measureSide, *measureFirst, *measureLast, 8, *measureLive, *measureRemote, false, false)
}

func measureTrials(t *testing.T, binary, log, side string, first, last, size int, live, remote, automatic, pilot bool) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := zigcheck.Configuration(live, "")
	must(err)
	if live && (len(cfg.Workers) != 4 || cfg.Provider != "" && cfg.Provider != "sortie") {
		t.Fatal("select exactly four Sortie workers")
	}
	if automatic {
		must(checkStudyRoute(cfg, live, remote, size))
	}
	zig, err := absolute("zig")
	must(err)
	bin, err := absolute(binary)
	must(err)
	root := t.TempDir()
	must(zigcheck.Setup(root, zig))
	runtime, err := os.MkdirTemp("", "gc-")
	must(err)
	defer os.RemoveAll(runtime)
	env, err := zigcheck.Environment(root, zig, runtime, "store", cfg, live, false)
	must(err)
	route := "auto"
	if remote {
		if !live {
			t.Fatal("the distributed sample requires the live fleet")
		}
		route = "remote"
	}
	args := []string{"build", "-j8", "-Doptimize=small"}
	if automatic {
		env = defaultEnvironment(env)
		args = []string{"build", "-Doptimize=small"}
		must(checkDefaults(env, args))
	} else {
		env = append(env, "GUST_ROUTE="+route, "GOMAXPROCS=4", "GUST_KEEPALIVE=1m")
	}
	s := suite{options: options{size: size, zig: zig, gust: bin}, root: root, env: env, out: io.Discard}
	defer func() {
		s.dir, s.env = root, env
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := s.command(ctx, bin, "workers", "disconnect").CombinedOutput(); err != nil {
			t.Errorf("closing private sessions: %v %s", err, out)
		}
	}()
	file, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	must(err)
	defer file.Close()
	enc := json.NewEncoder(file)
	for i := first; i <= last; i++ {
		s.seed = trialSeed(i, side == "candidate")
		if automatic {
			s.seed = automaticSeed(size, i, side, pilot)
		}
		if remote {
			s.seed += 9700000
		}
		trial := filepath.Join(root, fmt.Sprint(i))
		must(os.Mkdir(trial, 0700))
		var original, edited map[string][32]byte
		for _, name := range []string{"plain", "plain-edit", "first", "warm", "fresh", "edit"} {
			ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
			p := phase{name: name}
			switch name {
			case "plain", "first", "fresh":
				s.dir = filepath.Join(trial, name)
				s.env = append(slices.Clone(env), "GUST_CACHE_DIR="+filepath.Join(trial, "cache-"+name))
				_, err = generate(ctx, s.dir, zig, s.env, s.size, s.seed)
				must(err)
				if automatic && jsonWorkload(size) {
					must(writeJSONPrograms(s.dir, size, s.seed))
				}
			case "plain-edit", "edit":
				must(write(s.dir, "number.txt", "8"))
				p.first = 5
			}
			cmd := s.command(ctx, bin, append([]string{"--trace=json", "zig"}, args...)...)
			plain := name == "plain" || name == "plain-edit"
			if plain {
				cmd = s.command(ctx, zig, args...)
			}
			start := time.Now()
			raw, err := cmd.CombinedOutput()
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("trial %d %s: %v\n%s", i, name, err, raw)
			}
			o := resourceSample(i, s.seed, name, elapsed, cmd.ProcessState)
			files, err := s.outputs(ctx, p)
			cancel()
			must(err)
			if plain {
				if name == "plain" {
					original = files
				} else {
					edited = files
				}
				continue
			}
			want := original
			if name == "edit" {
				want = edited
			}
			if !maps.Equal(files, want) {
				t.Fatalf("trial %d %s differs from plain Zig", i, name)
			}
			if automatic {
				o.Automatic = &automaticEvidence{Arm: side, Programs: size, Pilot: pilot, Mode: "default"}
				o.Automatic.Workload = workloadName(size)
			}
			must(o.count(raw, cfg.Workers))
			if o.ClientHits+o.WorkerHits+o.LocalCompiles+o.RemoteCompiles+o.Passes != s.size+6 {
				t.Fatalf("incomplete trace for trial %d %s: %+v", i, name, o)
			}
			if automatic {
				must(o.checkAutomatic(side, size, i, name, pilot))
			}
			must(enc.Encode(o))
		}
		must(os.RemoveAll(trial))
		if automatic {
			t.Logf("%s programs=%d pilot=%v trial=%d verified", side, size, pilot, i)
			if !pilot && i == 5 {
				must(checkFirstFive(log, side, size))
			}
		}
	}
}
