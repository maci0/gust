package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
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
var jsonSizes = []int{48, 96, 192, 384}
var studySizes = slices.Concat([]int{64, 128, 256, 512}, jsonSizes)
var arms = []string{"baseline", "candidate"}

type automaticEvidence struct {
	Arm, Mode      string
	Programs       int
	Pilot          bool
	Compiles, Hits [4]int
	Workload       string `json:",omitempty"`
}

func jsonWorkload(size int) bool { return slices.Contains(jsonSizes, size) }

func checkStudyFleet(cfg fleet.Config, live, remote bool) error {
	if !live || remote || len(cfg.Workers) != 4 || cfg.Provider != "" && cfg.Provider != "sortie" || cfg.WorkerSlots != 0 || cfg.LocalJobs != 0 || cfg.Via == "" || cfg.Route != "" {
		return fmt.Errorf("automatic distribution requires four live Sortie workers via a gateway with default routing and slots")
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
	workload := ""
	if jsonWorkload(size) {
		workload = "json"
	}
	if e == nil || e.Arm != arm || e.Mode != "default" || e.Programs != size || e.Workload != workload || e.Pilot != pilot || o.Trial != trial || o.Phase != phase || o.Seed != automaticSeed(size, trial, arm, pilot) {
		return fmt.Errorf("invalid automatic evidence at %s trial %d %s", arm, trial, phase)
	}
	var hits, compiled, workers int
	for i, c := range e.Compiles {
		if c < 0 || e.Hits[i] < 0 {
			return fmt.Errorf("negative actions")
		}
		if c+e.Hits[i] > 0 {
			workers++
		}
		hits += e.Hits[i]
		compiled += c
	}
	if hits != o.WorkerHits || compiled != o.RemoteCompiles || workers != o.Workers || o.WallUS <= 0 || o.ClientHits < 0 || o.LocalCompiles < 0 || o.Passes < 0 || o.Passes >= size+6 || o.Passes+o.ClientHits+o.LocalCompiles+hits+compiled != size+6 {
		return fmt.Errorf("action accounting mismatch at %s trial %d %s", arm, trial, phase)
	}
	if o.Requested < int64(workers) || o.Requested > 4 || o.Retries < 0 || o.CPUUS < 0 || o.PeakKiB < 0 || o.InBlocks < 0 || o.OutBlocks < 0 ||
		o.Sent < 0 || o.Received < 0 || o.WireSent < 0 || o.WireReceived < 0 || o.DirectoryRequests < 0 || o.DirectorySent < 0 || o.DirectoryReceived < 0 ||
		o.Lookups < 0 || o.Fetches < 0 || o.Stale < 0 || o.Found < 0 || o.Found > int64(hits) || o.Stale > o.Fetches ||
		workers > 0 && (o.WireSent == 0 || o.WireReceived == 0) || workers == 0 && (o.Sent != 0 || o.Received != 0 || o.WireSent != 0 || o.WireReceived != 0) ||
		(phase == "first" || phase == "fresh") && o.ClientHits != 0 || arm == "baseline" && o.DirectoryRequests != 0 ||
		o.DirectoryRequests == 0 && (o.DirectorySent != 0 || o.DirectoryReceived != 0 || o.Lookups != 0) || o.Lookups == 0 && o.Fetches != 0 || o.Fetches == 0 && o.Found != 0 {
		return fmt.Errorf("invalid counters at %s trial %d %s", arm, trial, phase)
	}
	return nil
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
	if _, err := f.Seek(-1, 2); err != nil {
		return d, fmt.Errorf("empty study log: %w", err)
	}
	var end [1]byte
	if _, err := f.Read(end[:]); err != nil || end[0] != '\n' {
		return d, fmt.Errorf("truncated study log")
	}
	if _, err := f.Seek(0, 0); err != nil {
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
	for _, entry := range os.Environ() {
		if routingOverride(entry) && !strings.HasPrefix(entry, "GUST_KEEPALIVE=") {
			key, _, _ := strings.Cut(entry, "=")
			t.Fatalf("unset %s before measuring", key)
		}
	}
	cfg, err := zigcheck.Configuration(true, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkStudyFleet(cfg, true, false); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(*studyRoot)
	if err != nil {
		t.Fatal(err)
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
	check := func(path, arm string, size int, pilot bool) distribution {
		d, err := readStudy(path, arm, size, pilot)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	size := 0
	for _, n := range studySizes {
		ok := true
		for _, arm := range arms {
			path := filepath.Join(root, fmt.Sprintf("pilot-%d-%s.jsonl", n, arm))
			d := check(path, arm, n, true)
			if d.trials == 0 {
				measureTrials(t, bin(arm), path, arm, 1, 2, n, true, false, true, true)
				d = check(path, arm, n, true)
			}
			if d.trials != 2 {
				t.Fatal("two complete pilots required per revision")
			}
			t.Logf("pilot %d %s %+v", n, arm, d)
			ok = ok && d.qualifies()
		}
		if ok {
			size = n
			break
		}
	}
	if size == 0 {
		t.Fatal("no automatic workload qualified, full study blocked")
	}
	if *pilotsOnly {
		return
	}
	for block := range 10 {
		for i := range arms {
			arm := arms[(block+i)%2]
			path := filepath.Join(root, "natural-"+arm+".jsonl")
			d := check(path, arm, size, false)
			if d.trials >= 5 {
				if d.withCompile == 0 {
					t.Fatal("study failed first-five check")
				}
			}
			if d.trials > 100 {
				t.Fatal("too many trials")
			}
			last := (block + 1) * 10
			if d.trials >= last {
				continue
			}
			if d.trials < block*10 {
				t.Fatal("missing earlier block")
			}
			measureTrials(t, bin(arm), path, arm, d.trials+1, last, size, true, false, true, false)
		}
	}
	for _, arm := range arms {
		d := check(filepath.Join(root, "natural-"+arm+".jsonl"), arm, size, false)
		t.Logf("sample %s %+v", arm, d)
		if d.trials != 100 || !d.qualifies() {
			t.Fatalf("inconclusive automatic distribution for %s", arm)
		}
	}
}
