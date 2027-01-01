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
}

func trialSeed(i int, candidate bool) uint64 {
	n := 70000000 + 194*i
	if (i%2 == 1) == candidate {
		n += 97
	}
	return uint64(n)
}

func (o *observation) count(raw []byte, names []string) error {
	trace, err := zigcheck.Parse(raw)
	if err != nil {
		return err
	}
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("{")) {
			var e struct{ Event string }
			if json.Unmarshal(line, &e) == nil && e.Event == "summary" {
				if err := json.Unmarshal(line, o); err != nil {
					return err
				}
			}
		}
	}
	o.Passes, o.Retries = len(trace.Passes), len(trace.Retries)
	o.ClientHits, o.LocalCompiles = trace.Summary.Hits, trace.Summary.Local
	workers := map[string]bool{}
	for _, a := range trace.Actions {
		if a.Event != "remote" {
			continue
		}
		if !slices.Contains(names, a.Worker) {
			return fmt.Errorf("unregistered worker result")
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

// TestCacheComparison compares real builds, including those that never
// need a worker. Placement and cache hits are observations, not gates.
func TestCacheComparison(t *testing.T) {
	if *measureBin == "" {
		t.Skip("opt in with a binary and an output file")
	}
	if *measureLog == "" || (*measureSide != "baseline" && *measureSide != "candidate") || *measureFirst < 1 || *measureLast > 100 || *measureFirst > *measureLast {
		t.Fatal("invalid measurement request")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := zigcheck.Configuration(*measureLive, "")
	must(err)
	if *measureLive && (len(cfg.Workers) != 4 || cfg.Provider != "" && cfg.Provider != "sortie") {
		t.Fatal("select exactly four Sortie workers")
	}
	zig, err := absolute("zig")
	must(err)
	bin, err := absolute(*measureBin)
	must(err)
	root := t.TempDir()
	must(zigcheck.Setup(root, zig))
	runtime, err := os.MkdirTemp("", "gc-")
	must(err)
	defer os.RemoveAll(runtime)
	env, err := zigcheck.Environment(root, zig, runtime, "store", cfg, *measureLive, false)
	must(err)
	route := "auto"
	if *measureRemote {
		if !*measureLive {
			t.Fatal("the distributed sample requires the live fleet")
		}
		route = "remote"
	}
	env = append(env, "GUST_ROUTE="+route, "GOMAXPROCS=4", "GUST_KEEPALIVE=1m")
	s := suite{options: options{size: 8, jobs: 8, zig: zig, gust: bin}, root: root, env: env, out: io.Discard}
	defer func() {
		s.dir, s.env = root, env
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := s.command(ctx, bin, "workers", "disconnect").CombinedOutput(); err != nil {
			t.Errorf("closing private sessions: %v %s", err, out)
		}
	}()
	file, err := os.OpenFile(*measureLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	must(err)
	defer file.Close()
	enc := json.NewEncoder(file)
	for i := *measureFirst; i <= *measureLast; i++ {
		s.seed = trialSeed(i, *measureSide == "candidate")
		if *measureRemote {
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
			case "plain-edit", "edit":
				must(write(s.dir, "number.txt", "8"))
				p.first = 5
			}
			cmd := s.command(ctx, bin, "--trace=json", "zig", "build", "-j8", "-Doptimize=small")
			plain := name == "plain" || name == "plain-edit"
			if plain {
				cmd = s.command(ctx, zig, "build", "-j8", "-Doptimize=small")
			}
			start := time.Now()
			raw, err := cmd.CombinedOutput()
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("trial %d %s: %v\n%s", i, name, err, raw)
			}
			ps := cmd.ProcessState
			u := ps.SysUsage().(*syscall.Rusage)
			o := observation{Trial: i, Seed: s.seed, Phase: name, WallUS: elapsed.Microseconds(), CPUUS: (ps.UserTime() + ps.SystemTime()).Microseconds(), PeakKiB: u.Maxrss, InBlocks: u.Inblock, OutBlocks: u.Oublock}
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
			must(o.count(raw, cfg.Workers))
			if o.ClientHits+o.WorkerHits+o.LocalCompiles+o.RemoteCompiles+o.Passes != s.size+6 {
				t.Fatalf("incomplete trace for trial %d %s: %+v", i, name, o)
			}
			must(enc.Encode(o))
		}
		must(os.RemoveAll(trial))
	}
}
