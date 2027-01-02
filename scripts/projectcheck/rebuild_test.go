package main

import (
	"encoding/json"
	"fmt"
	"gust/scripts/internal/zigcheck"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func workloadLabel() string {
	name := "json"
	if *liveFields != 0 {
		name += fmt.Sprintf("-%d", *liveFields)
	}
	if *liveOptimization == "fast" {
		name += "-fast"
	}
	if *liveRecords > 1 {
		name += fmt.Sprintf("-x%d", *liveRecords)
	}
	return name
}

func loadSeed(trial, order int) uint64 { return uint64(800000000 + 211*(trial-1) + 97*order) }

func checkOriginalPair(trial, size int, workload string) error {
	for j := range 2 {
		arm := arms[(trial-1+j)%2]
		file := fmt.Sprintf("observed-%d-%s.jsonl", trial, arm)
		f, err := os.Open(filepath.Join("..", "..", "docs", "reports", "cache-discovery", file))
		if err != nil {
			return err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		for _, phase := range []string{"plain", "historical", "local", "first"} {
			var time struct {
				Phase  string
				WallUS int64
				Exit   int
			}
			var marker struct{ Verified string }
			if dec.Decode(&time) != nil || time.Phase != phase || time.WallUS <= 0 || time.Exit != 0 || dec.Decode(&marker) != nil || marker.Verified != phase {
				return fmt.Errorf("unverified original %s %s", arm, phase)
			}
		}
		var row workScreen
		if dec.Decode(&row) != nil || row.Automatic == nil || row.Automatic.Programs != size || row.Automatic.Arm != arm || row.Automatic.Mode != "default" || row.Automatic.Workload != workload || row.Seed != loadSeed(trial, j) || row.Trial != trial || row.Phase != "first" || len(row.Placement) != size || row.checkCounts() != nil || dec.Decode(new(any)) != io.EOF {
			return fmt.Errorf("mismatched original %s", arm)
		}
	}
	return nil
}

// H is a client hit and L is a new client result. A-D are exact directory
// hits, a-d ordinary worker hits and 1-4 new worker compilations.
func rebuildPlacement(tr zigcheck.Trace, size int, names []string, phase string) (string, int, error) {
	if len(tr.Actions) != size+6 || len(tr.Passes)+len(tr.Retries) != 0 || len(names) != 4 {
		return "", 0, fmt.Errorf("invalid rebuild graph")
	}
	var placement strings.Builder
	overtakes := 0
	for _, name := range programs(size) {
		e := tr.Actions[name]
		if e.Command != "build-exe" || (phase == "clean") != (e.Event == "hit") {
			return "", 0, fmt.Errorf("unexpected %s result for %s", phase, name)
		}
		switch e.Event {
		case "hit":
			placement.WriteByte('H')
		case "local":
			placement.WriteByte('L')
			if strings.HasPrefix(e.Reason, "finished before ") {
				overtakes++
			}
		case "remote":
			i := slices.Index(names, e.Worker)
			if i < 0 || e.Discovered && !e.Cached {
				return "", 0, fmt.Errorf("invalid worker result")
			}
			base := byte('1')
			if e.Discovered {
				base = 'A'
			} else if e.Cached {
				base = 'a'
			}
			placement.WriteByte(base + byte(i))
		default:
			return "", 0, fmt.Errorf("missing outcome")
		}
	}
	return placement.String(), overtakes, nil
}

func TestRebuildEvidence(t *testing.T) {
	if err := checkOriginalPair(1, 8192, "json"); err != nil {
		t.Fatal(err)
	}
	if checkOriginalPair(1, 8192, "json-64") == nil || checkOriginalPair(1, 16, "json") == nil {
		t.Fatal("mismatched inputs")
	}
	names := []string{"a", "b", "c", "d"}
	tr := zigcheck.Trace{Actions: map[string]zigcheck.Event{"generator": {}, "fixed": {}, "dynamic": {}, "capp": {}, "consumer": {}, "computed": {}}}
	for i, e := range []zigcheck.Event{{Event: "local", Reason: "finished before b"}, {Event: "remote", Worker: "b"}, {Event: "remote", Worker: "c", Cached: true}, {Event: "remote", Worker: "d", Cached: true, Discovered: true}} {
		e.Command = "build-exe"
		tr.Actions[fmt.Sprintf("part%d", i)] = e
	}
	if s, n, err := rebuildPlacement(tr, 4, names, "fresh"); err != nil || s != "L2cD" || n != 1 {
		t.Fatal(s, n, err)
	}
	if _, _, err := rebuildPlacement(tr, 4, names, "clean"); err == nil {
		t.Fatal("used worker on local restore")
	}
	for _, name := range programs(4) {
		tr.Actions[name] = zigcheck.Event{Event: "hit", Cached: true, Command: "build-exe"}
	}
	if s, _, err := rebuildPlacement(tr, 4, names, "clean"); err != nil || s != "HHHH" {
		t.Fatal(s, err)
	}
	if _, _, err := rebuildPlacement(tr, 4, names, "fresh"); err == nil {
		t.Fatal("hit with empty client")
	}
}
