package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/fleet"
)

// Re-read the actual published pilot and trial files with the same
// ordering and distribution checks used to resume a live campaign.
func TestPublishedAutomaticComparison(t *testing.T) {
	root := filepath.Join("..", "..", "docs", "reports", "cache-discovery")
	next, err := nextStudyBlock(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if next.path != "" {
		t.Fatalf("published automatic comparison incomplete, missing %s trial %d", next.arm, next.first)
	}
}

func TestRetainedPilotControls(t *testing.T) {
	// Some pilots retrieved existing results. None produced the required
	// multi-worker compilation evidence.
	for _, size := range []int{64, 128, 256, 512} {
		for _, arm := range arms {
			name := fmt.Sprintf("pilot-%d-%s.jsonl", size, arm)
			d, err := readStudy(filepath.Join("../../docs/reports/cache-discovery", name), arm, size, true)
			if err != nil || d.trials != 2 || d.qualifies() {
				t.Fatalf("%s: %+v %v", name, d, err)
			}
		}
	}
}

func TestStudyDirectSortie(t *testing.T) {
	t.Setenv("FLEET_ROOT", "")
	cfg := fleet.Config{Workers: []string{"gust-one", "gust-two", "gust-three", "gust-four"}, Sortie: "/opt/bin/sortie"}
	if err := checkStudyRoute(cfg, true, false, 80); err != nil {
		t.Fatal(err)
	}
	if checkStudyRoute(cfg, true, false, 768) == nil || checkStudyRoute(cfg, false, false, 80) == nil || checkStudyRoute(cfg, true, true, 80) == nil {
		t.Fatal("direct settings accepted for an incompatible study")
	}
	for _, bad := range []fleet.Config{
		{Via: "gateway", Workers: cfg.Workers, Sortie: cfg.Sortie},
		{Workers: cfg.Workers, Sortie: "sortie"},
		{Workers: cfg.Workers, Sortie: cfg.Sortie, LocalJobs: 2},
		{Workers: cfg.Workers, Sortie: cfg.Sortie, Provider: "ssh"},
	} {
		if checkStudyRoute(bad, true, false, 80) == nil {
			t.Fatal("accepted a direct override")
		}
	}
	t.Setenv("FLEET_ROOT", t.TempDir())
	if checkStudyRoute(cfg, true, false, 80) == nil {
		t.Fatal("accepted the simulation environment")
	}
}

func TestStudyDefaults(t *testing.T) {
	cfg := fleet.Config{Workers: []string{"gust-a", "gust-b", "gust-c", "gust-d"}, Via: "gateway"}
	if err := checkStudyFleet(cfg, true, false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*fleet.Config)
	}{
		{"too few", func(c *fleet.Config) { c.Workers = c.Workers[:3] }},
		{"duplicate", func(c *fleet.Config) { c.Workers = []string{"gust-a", "gust-a", "gust-b", "gust-c"} }},
		{"simulated", func(c *fleet.Config) { c.Via = "" }},
		{"custom provider", func(c *fleet.Config) { c.Provider = "stand-in" }},
		{"remote", func(c *fleet.Config) { c.Route = "remote" }},
		{"client cap", func(c *fleet.Config) { c.LocalJobs = 1 }},
		{"worker cap", func(c *fleet.Config) { c.WorkerSlots = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := cfg
			tc.change(&other)
			if checkStudyFleet(other, true, false) == nil {
				t.Fatal("accepted overridden fleet")
			}
		})
	}
	if checkStudyFleet(cfg, false, false) == nil || checkStudyFleet(cfg, true, true) == nil {
		t.Fatal("accepted fake or forced fleet")
	}
	args := []string{"build", "-Doptimize=small"}
	if checkDefaults(nil, append(args, "-j1")) == nil {
		t.Fatal("accepted fixed job count")
	}
	for _, entry := range []string{"GUST_ROUTE=remote", "GUST_WORKER_SLOTS=1", "GUST_LOCAL_JOBS=1", "GUST_KEEPALIVE=off", "GOMAXPROCS=1", "GUST_WORKER_BIN=other", "GUST_PROVIDER=other"} {
		env := []string{"LC_ALL=C", entry}
		if checkDefaults(env, args) == nil {
			t.Fatal(entry)
		}
		clean := defaultEnvironment(env)
		if checkDefaults(clean, args) != nil || len(clean) != 1 || clean[0] != "LC_ALL=C" {
			t.Fatal("bad clean environment", clean)
		}
	}
}

// States are local, cached-only, one compiler, two compilers, and
// two compilers without fresh-client participation.
func studyRows(t *testing.T, size int, arm string, pilot bool, states string) []byte {
	t.Helper()
	var rows bytes.Buffer
	enc := json.NewEncoder(&rows)
	for i, state := range states {
		for _, phase := range []string{"first", "warm", "fresh", "edit"} {
			e := &automaticEvidence{Arm: arm, Mode: "default", Programs: size, Pilot: pilot}
			if jsonWorkload(size) {
				e.Workload = "json"
			}
			o := observation{Trial: i + 1, Seed: automaticSeed(size, i+1, arm, pilot), Phase: phase, WallUS: 1, Requested: 4, Automatic: e}
			if phase == "first" {
				switch state {
				case 'L':
				case 'H':
					e.Hits = [4]int{1, 2}
				case 'S':
					e.Compiles = [4]int{3}
				case 'D', 'N':
					e.Compiles = [4]int{1, 2}
				default:
					t.Fatal(state)
				}
			}
			if phase == "fresh" && state != 'L' && state != 'N' {
				e.Hits = [4]int{2}
			}
			for k := range e.Compiles {
				o.WorkerHits += e.Hits[k]
				o.RemoteCompiles += e.Compiles[k]
				if e.Compiles[k]+e.Hits[k] > 0 {
					o.Workers++
				}
			}
			if o.Workers > 0 {
				o.Received, o.WireSent, o.WireReceived = 1, 1, 1
			}
			o.LocalCompiles = size + 6 - o.RemoteCompiles - o.WorkerHits
			if err := enc.Encode(o); err != nil {
				t.Fatal(err)
			}
		}
	}
	return rows.Bytes()
}

func TestStudyRejectsInvalidObservations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attempt.jsonl")
	good := string(studyRows(t, 48, "baseline", true, "DL"))
	for _, tc := range []struct{ name, old, replacement string }{
		{"phase", `"first"`, `"edit"`},
		{"trial", `"Trial":1`, `"Trial":2`},
		{"arm", `"baseline"`, `"candidate"`},
		{"pilot", `"Pilot":true`, `"Pilot":false`},
		{"mode", `"default"`, `"remote"`},
		{"size", `"Programs":48`, `"Programs":64`},
		{"workload", `"Workload":"json"`, `"Workload":"other"`},
		{"missing", `"Passes":0,`, ""},
		{"mismatch", `"RemoteCompiles":3`, `"RemoteCompiles":4`},
		{"miscounted workers", `"Workers":2`, `"Workers":1`},
		{"invalid enrollment", `[1,2,0,0]`, `[1,2,0,0,1]`},
		{"extra field", `"Retries":0`, `"Retries":0,"unknown":1`},
		{"negative", `"WireSent":1`, `"WireSent":-1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modified := strings.Replace(good, tc.old, tc.replacement, 1)
			if modified == good {
				t.Fatal("test did not modify the data")
			}
			if err := os.WriteFile(path, []byte(modified), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readStudy(path, "baseline", 48, true); err == nil {
				t.Fatal("accepted invalid pilot")
			}
		})
	}
}

func TestStudyDistributionCriteria(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pilot.jsonl")
	for _, tc := range []struct {
		states string
		want   bool
	}{
		{"LL", false}, {"HH", false}, {"SS", false}, {"NN", false}, {"DL", true}, {"DD", true}, {"HD", true},
	} {
		if err := os.WriteFile(path, studyRows(t, 64, "baseline", true, tc.states), 0600); err != nil {
			t.Fatal(err)
		}
		d, err := readStudy(path, "baseline", 64, true)
		if err != nil || d.qualifies() != tc.want {
			t.Fatalf("%s: %+v %v", tc.states, d, err)
		}
	}
	if err := os.WriteFile(path, studyRows(t, 8, "baseline", true, "LL"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readStudy(path, "baseline", 8, true); err == nil {
		t.Fatal("accepted eight-program control")
	}
	if err := os.WriteFile(path, studyRows(t, 64, "baseline", false, "LHHLLDDDDD"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readStudy(path, "baseline", 64, false); err == nil {
		t.Fatal("resume bypassed first five checks")
	}
	if err := os.WriteFile(path, studyRows(t, 64, "baseline", false, "LLLLD"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkFirstFive(path, "baseline", 64); err != nil {
		t.Fatal(err)
	}
	if d, err := readStudy(path, "baseline", 64, false); err != nil || d.qualifies() {
		t.Fatalf("minority of first builds qualified: %+v %v", d, err)
	}
}

func TestStudyBlockSequence(t *testing.T) {
	dir := t.TempDir()
	next := func(arm string, size, first, last int, pilot bool) string {
		t.Helper()
		b, err := nextStudyBlock(dir, false)
		if err != nil || b.arm != arm || b.size != size || b.first != first || b.last != last || b.pilot != pilot {
			t.Fatalf("next request %+v, %v", b, err)
		}
		return b.path
	}
	fail := func() {
		t.Helper()
		if b, err := nextStudyBlock(dir, false); err == nil {
			t.Fatalf("accepted invalid resume %+v", b)
		}
	}
	write := func(path string, rows []byte) {
		t.Helper()
		if err := os.WriteFile(path, rows, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// One arm alone cannot qualify. The next size must run in order.
	path := next("baseline", 64, 1, 2, true)
	write(path, studyRows(t, 64, "baseline", true, "D"))
	write(next("baseline", 64, 2, 2, true), studyRows(t, 64, "baseline", true, "DD"))
	write(next("candidate", 64, 1, 2, true), studyRows(t, 64, "candidate", true, "SS"))
	write(next("baseline", 128, 1, 2, true), studyRows(t, 128, "baseline", true, "DD"))
	write(next("candidate", 128, 1, 2, true), studyRows(t, 128, "candidate", true, "DD"))
	if b, err := nextStudyBlock(dir, true); err != nil || b.path != "" {
		t.Fatal("pilot-only continued", b, err)
	}
	path = next("baseline", 128, 1, 10, false)
	ten := studyRows(t, 128, "baseline", false, strings.Repeat("D", 10))
	write(path, ten[:len(ten)-1])
	fail()
	write(path, ten[:bytes.IndexByte(ten, '\n')+1])
	fail()
	write(path, studyRows(t, 128, "baseline", false, "DDD"))
	next("baseline", 128, 4, 10, false)
	write(path, ten)
	other := next("candidate", 128, 1, 10, false)
	write(other, studyRows(t, 128, "candidate", false, strings.Repeat("D", 10)))
	next("candidate", 128, 11, 20, false)
	write(path, studyRows(t, 128, "baseline", false, strings.Repeat("D", 11)))
	fail()
	write(other, studyRows(t, 128, "candidate", false, strings.Repeat("D", 20)))
	next("baseline", 128, 12, 20, false)
	write(path, studyRows(t, 128, "baseline", false, strings.Repeat("D", 100)))
	write(other, studyRows(t, 128, "candidate", false, strings.Repeat("S", 100)))
	fail()
	write(other, studyRows(t, 128, "candidate", false, strings.Repeat("D", 100)))
	next("", 0, 0, 0, false)
	write(filepath.Join(dir, "pilot-256-baseline.jsonl"), studyRows(t, 256, "baseline", true, "DD"))
	fail()
}

func TestMeasurementControls(t *testing.T) {
	for _, live := range []bool{false, true} {
		for _, remote := range []bool{false, true} {
			for _, small := range []bool{false, true} {
				want := !live && !remote && !small || live && remote != small
				if got := checkControl(live, remote, small) == nil; got != want {
					t.Errorf("live=%t remote=%t small=%t allowed=%t want %t", live, remote, small, got, want)
				}
			}
		}
	}
}

func TestMeasurementRemoteTrace(t *testing.T) {
	key := strings.Repeat("0", 64)
	workers := []string{"gust-a", "gust-b", "gust-c", "gust-d"}
	raw := fmt.Sprintf(`{"event":"remote","key":"%[1]s","worker":"gust-b","name":"part1","command":"build-exe","cached":false,"received_bytes":4}
{"event":"remote","key":"%[1]s","worker":"gust-a","name":"part2","command":"build-exe","cached":true,"discovered":true,"received_bytes":5}
{"event":"remote","key":"%[1]s","worker":"gust-b","name":"part3","command":"build-exe","cached":true,"received_bytes":6}
{"event":"local","key":"%[1]s","name":"part4","command":"build-exe","cached":false}
{"event":"hit","key":"%[1]s","name":"part5","command":"build-exe","cached":true}
{"event":"retry"}
{"event":"summary","remote":3,"local":1,"hits":1,"result_hits":1,"workers_requested":4,"directory_sent_bytes":4,"directory_received_bytes":7,"directory_requests":2,"result_lookups":2,"result_fetches":1}
`, key)
	o := observation{Automatic: &automaticEvidence{}}
	if err := o.count([]byte(raw), workers); err != nil {
		t.Fatal(err)
	}
	if o.Automatic.Compiles != [4]int{0, 1, 0, 0} || o.Automatic.Hits != [4]int{1, 1, 0, 0} || o.Workers != 2 || o.Requested != 4 ||
		o.RemoteCompiles != 1 || o.WorkerHits != 2 || o.Found != 1 || o.ClientHits != 1 || o.LocalCompiles != 1 || o.Retries != 1 ||
		o.Received != 15 || o.DirectorySent != 4 || o.DirectoryReceived != 7 || o.DirectoryRequests != 2 || o.Lookups != 2 || o.Fetches != 1 {
		t.Fatalf("miscounted actions %+v worker evidence %+v", o, *o.Automatic)
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"absent", `"cached":false,`, ""},
		{"null", `"cached":false`, `"cached":null`},
		{"invalid", `"cached":false`, `"cached":"false"`},
		{"unregistered", "gust-a", "gust-other"},
		{"contradiction", `"cached":true,"discovered"`, `"cached":false,"discovered"`},
		{"missing discovery", `"result_hits":1`, `"result_hits":0`},
		{"bad reservation", `"workers_requested":4`, `"workers_requested":1`},
		{"bad remote total", `"remote":3`, `"remote":2`},
		{"bad output", `"received_bytes":4`, `"received_bytes":-1`},
		{"local with worker", `"event":"local"`, `"event":"local","worker":"gust-a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := observation{Automatic: &automaticEvidence{}}
			if err := o.count([]byte(strings.Replace(raw, tc.old, tc.replacement, 1)), workers); err == nil {
				t.Fatal("accepted invalid trace")
			}
		})
	}
}
