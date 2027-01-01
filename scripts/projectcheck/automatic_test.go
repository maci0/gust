package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gust/internal/fleet"
	"gust/scripts/internal/zigcheck"
)

var studyRoot = flag.String("automatic-study", "", "private directory containing both binary trees and experiment logs")
var pilotsOnly = flag.Bool("automatic-pilots", false, "only run the two-arm distribution gate")
var jsonSizes = []int{48, 96, 192, 384, 768, 1024}
var directSizes = []int{80, 160, 320, 640, 960}
var studySizes = slices.Concat([]int{64, 128, 256, 512}, jsonSizes, directSizes)
var arms = []string{"baseline", "candidate"}

type automaticEvidence struct {
	Arm, Mode      string
	Programs       int
	Pilot          bool
	Compiles, Hits [4]int
	Workload       string `json:",omitempty"`
}

func workloadName(size int) string {
	if slices.Contains(directSizes, size) {
		return "json-direct"
	}
	if slices.Contains(jsonSizes, size) {
		return "json"
	}
	return ""
}

func jsonWorkload(size int) bool { return workloadName(size) != "" }

func checkStudyFleet(cfg fleet.Config, live, remote bool) error {
	if !live || remote || len(cfg.Workers) != 4 || cfg.Provider != "" && cfg.Provider != "sortie" || cfg.WorkerSlots != 0 || cfg.LocalJobs != 0 || cfg.Via == "" || cfg.Route != "" {
		return fmt.Errorf("automatic distribution requires four live Sortie workers via a gateway with default routing and slots")
	}
	return cfg.Validate()
}

func checkStudyRoute(cfg fleet.Config, live, remote bool, size int) error {
	if !slices.Contains(directSizes, size) {
		return checkStudyFleet(cfg, live, remote)
	}
	if !live || remote || len(cfg.Workers) != 4 || cfg.Via != "" || cfg.WorkerSlots != 0 || cfg.LocalJobs != 0 || cfg.Route != "" ||
		(cfg.Provider != "" && cfg.Provider != "sortie") || !filepath.IsAbs(cfg.Sortie) || filepath.Base(cfg.Sortie) != "sortie" || os.Getenv("FLEET_ROOT") != "" {
		return fmt.Errorf("direct study requires the absolute installed Sortie path, four VMs, default slots and no gateway")
	}
	return cfg.Validate()
}

func routingOverride(entry string) bool {
	key, _, _ := strings.Cut(entry, "=")
	switch key {
	case "GOMAXPROCS", "GUST_LOCAL_JOBS", "GUST_WORKER_SLOTS", "GUST_ROUTE", "GUST_KEEPALIVE", "GUST_WORKER_BIN", "GUST_WORKERS", "GUST_ZIG_SHIM", "GUST_PROVIDER", "GUST_VIA", "GUST_SORTIE":
		return true
	}
	return false
}

func defaultEnvironment(env []string) []string {
	return slices.DeleteFunc(env, routingOverride)
}

func checkDefaults(env, args []string) error {
	if slices.ContainsFunc(env, routingOverride) || !slices.Equal(args, []string{"build", "-Doptimize=small"}) {
		return fmt.Errorf("automatic study forbids routing, job and session overrides")
	}
	return nil
}

func automaticSeed(size, trial int, arm string, pilot bool) uint64 {
	n := 130000000 + size*100000 + trial*211
	if pilot {
		n += 50000
	}
	if (trial%2 == 1) == (arm == "candidate") {
		n += 97
	}
	return uint64(n)
}

func (o observation) checkAutomatic(arm string, size, trial int, phase string, pilot bool) error {
	e := o.Automatic
	workload := workloadName(size)
	if e == nil || e.Arm != arm || e.Mode != "default" || e.Programs != size || e.Workload != workload || e.Pilot != pilot || o.Trial != trial || o.Phase != phase || o.Seed != automaticSeed(size, trial, arm, pilot) {
		return fmt.Errorf("invalid automatic evidence at %s trial %d %s", arm, trial, phase)
	}
	return o.checkCounts()
}

func (o observation) checkCounts() error {
	e := o.Automatic
	arm, size, phase, trial := e.Arm, e.Programs, o.Phase, o.Trial
	var hits, compiled, workers int
	for i, c := range e.Compiles {
		if c < 0 || e.Hits[i] < 0 || c > size+6 || e.Hits[i] > size+6 {
			return fmt.Errorf("worker action count out of range")
		}
		if c+e.Hits[i] > 0 {
			workers++
		}
		hits += e.Hits[i]
		compiled += c
	}
	var reason string
	switch {
	case hits != o.WorkerHits || compiled != o.RemoteCompiles || workers != o.Workers || o.Requested < int64(workers) || o.Requested > 4:
		reason = "worker totals do not match"
	case min(o.ClientHits, o.LocalCompiles, o.Passes, o.Retries) < 0 || max(o.ClientHits, o.LocalCompiles) > size+6 || o.Passes >= size+6 ||
		o.Passes+o.ClientHits+o.LocalCompiles+hits+compiled != size+6:
		reason = "invalid action counts"
	case (phase == "first" || phase == "fresh") && o.ClientHits != 0:
		reason = "client hit in an empty store"
	case o.WallUS <= 0 || min(o.CPUUS, o.PeakKiB, o.InBlocks, o.OutBlocks) < 0:
		reason = "invalid resource measurements"
	case min(o.Sent, o.Received, o.WireSent, o.WireReceived) < 0 ||
		workers > 0 && (o.WireSent == 0 || o.WireReceived == 0) ||
		workers == 0 && max(o.Sent, o.Received, o.WireSent, o.WireReceived) > 0:
		reason = "worker transfers disagree with placement"
	case min(o.DirectoryRequests, o.DirectorySent, o.DirectoryReceived, o.Lookups, o.Fetches, o.Stale, o.Found) < 0 ||
		arm == "baseline" && o.DirectoryRequests != 0 ||
		o.DirectoryRequests == 0 && max(o.DirectorySent, o.DirectoryReceived, o.Lookups) > 0 ||
		o.Lookups == 0 && o.Fetches != 0 || o.Fetches == 0 && o.Found != 0 || o.Found > int64(hits) || o.Stale > o.Fetches:
		reason = "inconsistent directory activity"
	default:
		return nil
	}
	return fmt.Errorf("%s trial %d %s: %s", arm, trial, phase, reason)
}

type distribution struct {
	trials, withCompile, multi, fresh int
}

func (d distribution) qualifies() bool {
	return d.trials > 0 && d.withCompile*2 >= d.trials && d.multi > 0 && d.fresh > 0
}

func readStudy(path, arm string, size int, pilot bool) (distribution, error) {
	var d distribution
	if !slices.Contains(arms, arm) || !slices.Contains(studySizes, size) {
		return d, fmt.Errorf("unknown automatic study arm or workload")
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	defer f.Close()
	if _, err := f.Seek(-1, io.SeekEnd); err != nil {
		return d, fmt.Errorf("empty study log: %w", err)
	}
	var end [1]byte
	if _, err := f.Read(end[:]); err != nil || end[0] != '\n' {
		return d, fmt.Errorf("truncated study log")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return d, err
	}
	phases := [...]string{"first", "warm", "fresh", "edit"}
	scan := bufio.NewScanner(f)
	n := 0
	for scan.Scan() {
		var o observation
		if err := json.Unmarshal(scan.Bytes(), &o); err != nil {
			return d, err
		}
		// Only resume this runner's own records. The decoder otherwise
		// silently fills missing fields and truncates overlong arrays.
		canonical, err := json.Marshal(o)
		if err != nil || !bytes.Equal(canonical, scan.Bytes()) {
			return d, fmt.Errorf("%s line %d: expected an unmodified measurement row", arm, n+1)
		}
		if err := o.checkAutomatic(arm, size, n/4+1, phases[n%4], pilot); err != nil {
			return d, err
		}
		switch o.Phase {
		case "first":
			distinct := 0
			for _, c := range o.Automatic.Compiles {
				if c > 0 {
					distinct++
				}
			}
			if distinct > 0 {
				d.withCompile++
			}
			if distinct > 1 {
				d.multi++
			}
		case "fresh":
			if o.Workers > 0 {
				d.fresh++
			}
		}
		n++
		if !pilot && n == 20 && d.withCompile == 0 {
			return d, fmt.Errorf("no new first-build compilations after five %s trials", arm)
		}
		if pilot && n > 8 || n > 400 {
			return d, fmt.Errorf("%s has more than the planned number of trials", arm)
		}
	}
	if err := scan.Err(); err != nil {
		return d, err
	}
	if n%4 != 0 {
		return d, fmt.Errorf("%s incomplete trial %d, preserve failed attempt before resuming", arm, n/4+1)
	}
	d.trials = n / 4
	return d, nil
}

func checkFirstFive(path, arm string, size int) error {
	d, err := readStudy(path, arm, size, false)
	if err != nil {
		return err
	}
	if d.trials != 5 {
		return fmt.Errorf("expected five complete %s trials", arm)
	}
	return nil
}

type studyBlock struct {
	path, arm         string
	size, first, last int
	pilot             bool
}

// A resume must be a prefix of the same experiment. Never skip missing
// pilots, reuse an incomplete trial or switch the workload between arms.
func nextStudyBlock(root string, pilotOnly bool) (studyBlock, error) {
	var done studyBlock
	files, err := os.ReadDir(root)
	if err != nil {
		return done, err
	}
	pending := map[string]bool{}
	for _, file := range files {
		name := file.Name()
		if strings.HasSuffix(name, ".jsonl") && (strings.HasPrefix(name, "pilot-") || strings.HasPrefix(name, "natural-")) {
			pending[name] = true
		}
	}
	size := 0
	for _, n := range studySizes {
		qualified := true
		for _, arm := range arms {
			name := fmt.Sprintf("pilot-%d-%s.jsonl", n, arm)
			path := filepath.Join(root, name)
			delete(pending, name)
			d, err := readStudy(path, arm, n, true)
			if err != nil {
				return done, fmt.Errorf("%s: %w", name, err)
			}
			if d.trials < 2 {
				if len(pending) > 0 {
					return done, fmt.Errorf("later evidence exists before %s completed", name)
				}
				return studyBlock{path, arm, n, d.trials + 1, 2, true}, nil
			}
			qualified = qualified && d.qualifies()
		}
		if qualified {
			size = n
			break
		}
	}
	if size == 0 {
		return done, fmt.Errorf("no automatic workload qualified, full study blocked")
	}
	var samples [2]distribution
	for i, arm := range arms {
		name := "natural-" + arm + ".jsonl"
		delete(pending, name)
		samples[i], err = readStudy(filepath.Join(root, name), arm, size, false)
		if err != nil {
			return done, fmt.Errorf("%s: %w", name, err)
		}
	}
	if len(pending) > 0 {
		return done, fmt.Errorf("unexpected evidence beyond the first qualifying size %d", size)
	}

	var expected [2]int
	for block := range 10 {
		for pos := range arms {
			i := (block + pos) % 2
			last := (block + 1) * 10
			if samples[i].trials >= last {
				expected[i] = last
				continue
			}
			if samples[1-i].trials != expected[1-i] {
				return done, fmt.Errorf("out-of-order samples before %s trial %d", arms[i], samples[i].trials+1)
			}
			if pilotOnly {
				return done, nil
			}
			path := filepath.Join(root, "natural-"+arms[i]+".jsonl")
			return studyBlock{path, arms[i], size, samples[i].trials + 1, last, false}, nil
		}
	}
	for i, d := range samples {
		if !d.qualifies() {
			return done, fmt.Errorf("inconclusive automatic distribution for %s: %+v", arms[i], d)
		}
	}
	return done, nil
}

func studyTools(t *testing.T, root string) func(string) string {
	t.Helper()
	for _, entry := range os.Environ() {
		if routingOverride(entry) && !strings.HasPrefix(entry, "GUST_KEEPALIVE=") {
			key, _, _ := strings.Cut(entry, "=")
			t.Fatalf("unset %s before measuring", key)
		}
	}
	bin := func(arm string) string { return filepath.Join(root, arm, "bin", "gust") }
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, pair := range [][3]string{{"zig", "version", "0.17.1"}, {bin("baseline"), "version", "gust dev (e84b9606fcc7)"}, {bin("candidate"), "version", "gust dev (4b3a39732bab)"}} {
		out, err := exec.CommandContext(ctx, pair[0], pair[1]).Output()
		if err != nil || strings.TrimSpace(string(out)) != pair[2] {
			t.Fatalf("expected %s, got %q (%v)", pair[2], out, err)
		}
	}
	return bin
}

func TestAutomaticDistribution(t *testing.T) {
	if *studyRoot == "" {
		if *pilotsOnly {
			t.Fatal("-automatic-pilots requires -automatic-study")
		}
		t.Skip("opt in with -automatic-study")
	}
	if *measureBin != "" || *measureRemote || *measureLive || *measureSmall || *measureLog != "" || *measureSide != "" || *measureFirst != 1 || *measureLast != 100 || os.Getenv("GUST_CONFIG") == "" {
		t.Fatal("use only -automatic-study with a private four-worker configuration")
	}
	cfg, err := zigcheck.Configuration(true, "")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(*studyRoot)
	if err != nil {
		t.Fatal(err)
	}
	bin := studyTools(t, root)
	for {
		b, err := nextStudyBlock(root, *pilotsOnly)
		if err != nil {
			t.Fatal(err)
		}
		if b.path == "" {
			return
		}
		if err := checkStudyRoute(cfg, true, false, b.size); err != nil {
			t.Fatalf("next workload (%d programs): %v", b.size, err)
		}
		measureTrials(t, bin(b.arm), b.path, b.arm, b.first, b.last, b.size, true, false, true, b.pilot)
		d, err := readStudy(b.path, b.arm, b.size, b.pilot)
		if err != nil {
			t.Fatal(err)
		}
		if d.trials != b.last {
			t.Fatalf("%s verified %d trials, expected %d", b.arm, d.trials, b.last)
		}
		t.Logf("size=%d arm=%s pilot=%v %+v", b.size, b.arm, b.pilot, d)
	}
}
