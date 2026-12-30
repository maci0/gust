package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordedMatrix(t *testing.T) {
	raw, err := os.ReadFile("../../docs/reports/engine-data.csv")
	if err != nil {
		t.Fatal(err)
	}
	d, err := readCSV(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	total, err := d.validate()
	if err != nil || len(d) != 640 || total != 8448 {
		t.Fatalf("got %d series, %d runs, %v", len(d), total, err)
	}
	for g, s := range d {
		rounds, jobs := 16, 32
		if g.host == "local" {
			rounds = 24
		}
		if g.size == "large" {
			rounds /= 2
		}
		if g.size == "large" || g.scenario == "compile" {
			jobs = 4
		}
		if len(s.values) != rounds || s.slots != 4 || s.jobs != jobs {
			t.Fatalf("unexpected experiment shape for %+v", g)
		}
	}
	var out bytes.Buffer
	if err := d.writeCSV(&out); err != nil || !bytes.Equal(raw, out.Bytes()) {
		t.Fatalf("recorded file did not round-trip in canonical order: %v", err)
	}
	g := group{"local", workloads()[0], variants[0]}
	s := d[g]
	p := s.values[0]
	s.values[0] = point{p.bytes + 1, p.ready, p.wall}
	if _, err := d.validate(); err == nil {
		t.Fatal("accepted different seeded object lengths")
	}
	s.values[0] = p
	s.jobs++
	if _, err := d.validate(); err == nil {
		t.Fatal("accepted a job count change")
	}
	s.jobs--
	delete(s.values, 1)
	if _, err := d.validate(); err == nil {
		t.Fatal("accepted a missing round")
	}
	delete(d, g)
	if _, err := d.validate(); err == nil {
		t.Fatal("accepted a missing series")
	}
}

func TestMalformedInputs(t *testing.T) {
	const record = `{"host":"local","scenario":"partial","variant":"ZGG","round":0,"slots":4,"jobs":4,"client_hits":3,"worker_hits":0,"compiles":1,"object_bytes":16,"ready_us":2,"wall_us":50}`
	load := func(data string) error {
		return dataset{}.loadJSON(strings.NewReader(data), "local", "small", "baseline")
	}
	if err := load(record); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		record + "\n" + record,
		strings.Replace(record, `"worker_hits":0,`, "", 1),
		strings.Replace(record, `"compiles":1`, `"compiles":0`, 1),
		strings.Replace(record, `"round":0`, `"large":true,"tuned":false,"round":0`, 1),
		strings.Replace(record, "local", "other", 1),
		strings.Replace(record, "ZGG", "ZAG", 1),
		strings.Replace(record, `"slots":4`, `"slots":0`, 1),
		strings.Replace(record, `"wall_us":50`, `"wall_us":1`, 1),
	} {
		if err := load(bad); err == nil {
			t.Errorf("accepted malformed record %s", bad)
		}
	}
	prefix := strings.Join(header, ",") + "\nlocal,small,baseline,worker,GGG,4,4,"
	for _, bad := range []string{"1,1 2,2", "1,0,3", "-1,1,2", "1,1,NaN"} {
		if _, err := readCSV(strings.NewReader(prefix + bad)); err == nil {
			t.Errorf("accepted malformed vectors %s", bad)
		}
	}
}

func TestPairing(t *testing.T) {
	times := func(walls ...int64) *series {
		s := &series{values: map[int]point{}}
		for i, wall := range walls {
			s.values[i] = point{wall: wall}
		}
		return s
	}
	// The ratio of independent medians would give 70% here.
	if got := metrics["wall"].saving(times(10, 100, 1000), times(30, 10, 100)); got != 90 {
		t.Fatalf("paired savings = %v, want 90", got)
	}
	if got := metrics["wall"].saving(times(100), times(200)); got != -100 {
		t.Fatalf("regression = %v, want -100", got)
	}
	s := times(2000, 5000, 7000)
	s.values[0] = point{wall: 2000, ready: 1000}
	s.values[1] = point{wall: 5000, ready: 4000}
	s.values[2] = point{wall: 7000, ready: 2000}
	if metrics["ready"].elapsed(s) != 2 || metrics["after"].elapsed(s) != 1 {
		t.Fatal("expected median of individual elapsed intervals")
	}
}

func TestPackAndBalance(t *testing.T) {
	dir := t.TempDir()
	files := map[string]*bytes.Buffer{}
	for _, host := range []string{"local", "a", "b"} {
		scope, rounds := "fleet", 1
		if host == "local" {
			scope = "local"
		} else if host == "b" {
			rounds = 3
		}
		for _, w := range workloads() {
			name := "engine-" + scope
			if w.size == "large" {
				name = "engine-large-" + scope + "-" + w.profile
			} else if w.profile == "tuned" {
				name += "-tuned"
			}
			if files[name] == nil {
				files[name] = new(bytes.Buffer)
			}
			counters := map[string]string{
				"client":  `"client_hits":4,"worker_hits":0,"compiles":0`,
				"worker":  `"client_hits":0,"worker_hits":4,"compiles":0`,
				"partial": `"client_hits":3,"worker_hits":0,"compiles":1`,
				"compile": `"client_hits":0,"worker_hits":0,"compiles":4`,
			}
			for _, v := range variants {
				wall := 1000
				if host == "a" && v[0] == 'Z' {
					wall = 500
				}
				for i := range rounds {
					fmt.Fprintf(files[name], `{"host":%q,"large":%t,"tuned":%t,"scenario":%q,"variant":%q,"round":%d,"slots":4,"jobs":4,%s,"object_bytes":8,"ready_us":2,"wall_us":%d}`+"\n",
						host, w.size == "large", w.profile == "tuned", w.scenario, v, i, counters[w.scenario], wall)
				}
			}
		}
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "data.csv")
	var out bytes.Buffer
	if err := run(path, dir, "effects", "wall", &out); err != nil {
		t.Fatal(err)
	}
	// Fleet is 50% and 0%. Pooling all rounds would give 0%.
	report := strings.Join(strings.Fields(out.String()), " ")
	if !strings.Contains(report, "baseline small client shim +25.0% 0.0% +50.0%") ||
		!strings.Contains(report, "baseline small client coordinator 0.0% 0.0% 0.0%") {
		t.Fatalf("unexpected role effects\n%s", report)
	}
	out.Reset()
	want := "VERIFIED   640 runs   384 groups   3 hosts\n" +
		"ACTIONS    2560 total   5120 object bytes\n" +
		"           1120 client hits   640 worker hits   800 compiles\n"
	if err := run(path, "", "check", "wall", &out); err != nil || out.String() != want {
		t.Fatalf("check %v, %s", err, out.String())
	}
	if err := os.Truncate(filepath.Join(dir, "engine-fleet.jsonl"), 0); err != nil {
		t.Fatal(err)
	}
	if err := run(path, dir, "check", "wall", &out); err == nil {
		t.Fatal("accepted empty fleet log")
	}
	if err := run(path, "", "check", "wall", &out); err != nil {
		t.Fatalf("damaged the previous dataset: %v", err)
	}
}
