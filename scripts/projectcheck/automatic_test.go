package main

import (
	"bufio"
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
)

var studyRoot = flag.String("automatic-study", "", "private directory containing both binary trees and experiment logs")
var pilotsOnly = flag.Bool("automatic-pilots", false, "only run the two-arm distribution gate")
var studySizes = []int{64, 128, 256, 512}
var arms = []string{"baseline", "candidate"}

type automaticEvidence struct {
	Arm, Mode      string
	Programs       int
	Pilot          bool
	Compiles, Hits [4]int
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
	if e == nil || e.Arm != arm || e.Mode != "default" || e.Programs != size || e.Pilot != pilot || o.Trial != trial || o.Phase != phase || o.Seed != automaticSeed(size, trial, arm, pilot) {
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
	if hits != o.WorkerHits || compiled != o.RemoteCompiles || workers != o.Workers || o.WallUS <= 0 || o.ClientHits < 0 || o.LocalCompiles < 0 || o.Passes < 0 || o.Passes+o.ClientHits+o.LocalCompiles+hits+compiled != size+6 {
		return fmt.Errorf("action accounting mismatch at %s trial %d %s", arm, trial, phase)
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
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	defer f.Close()
	phases := [...]string{"first", "warm", "fresh", "edit"}
	scan := bufio.NewScanner(f)
	n := 0
	for scan.Scan() {
		var o observation
		if err := json.Unmarshal(scan.Bytes(), &o); err != nil {
			return d, err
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
	if d.trials != 5 || d.withCompile == 0 {
		return fmt.Errorf("no new first-build compilations after five %s trials", arm)
	}
	return nil
}

func TestAutomaticDistribution(t *testing.T) {
	if *studyRoot == "" {
		t.Skip("opt in with -automatic-study")
	}
	if *measureBin != "" || *measureRemote || *measureLive || os.Getenv("GUST_CONFIG") == "" {
		t.Fatal("use only -automatic-study with a private four-worker configuration")
	}
	for _, entry := range os.Environ() {
		if routingOverride(entry) && !strings.HasPrefix(entry, "GUST_KEEPALIVE=") {
			key, _, _ := strings.Cut(entry, "=")
			t.Fatalf("unset %s before measuring", key)
		}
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
