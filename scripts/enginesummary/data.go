// Command enginesummary validates and compares complete matched runs of
// scripts/enginebench. It never launches a compiler or contacts a worker.
package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	variants  = []string{"GGG", "GGZ", "GZG", "GZZ", "ZGG", "ZGZ", "ZZG", "ZZZ"}
	scenarios = []string{"client", "worker", "partial", "compile"}
	sizes     = []string{"small", "large"}
	profiles  = []string{"baseline", "tuned"}
	hostname  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	header    = []string{"host", "size", "profile", "scenario", "variant", "slots", "jobs", "object_bytes", "ready_us", "wall_us"}
)

type workload struct{ size, profile, scenario string }
type group struct {
	host string
	workload
	variant string
}
type point struct{ bytes, ready, wall int64 }
type series struct {
	slots, jobs int
	values      map[int]point
}
type dataset map[group]*series

// Counters are fixed by the benchmark. Check them against each source
// record so the CSV only needs the scenario and job count.
func caseCounts(scenario string, jobs int) (client, worker, compiles int) {
	switch scenario {
	case "client":
		client = jobs
	case "worker":
		worker = jobs
	case "partial":
		client = jobs - 1
	}
	return client, worker, jobs - client - worker
}

func (d dataset) add(g group, slots, jobs, round int, p point) error {
	if !hostname.MatchString(g.host) || !slices.Contains(sizes, g.size) || !slices.Contains(profiles, g.profile) ||
		!slices.Contains(scenarios, g.scenario) || !slices.Contains(variants, g.variant) {
		return fmt.Errorf("invalid engine group %+v", g)
	}
	if slots < 1 || jobs < 1 || round < 0 || p.bytes <= 0 || p.ready <= 0 || p.wall <= p.ready {
		return fmt.Errorf("invalid counters or timings for %+v round %d", g, round)
	}
	s := d[g]
	if s == nil {
		s = &series{slots, jobs, make(map[int]point)}
		d[g] = s
	}
	if _, ok := s.values[round]; ok {
		return fmt.Errorf("duplicate %+v round %d", g, round)
	}
	if slots != s.slots || jobs != s.jobs {
		return fmt.Errorf("changed slots or job count for %+v", g)
	}
	s.values[round] = p
	return nil
}

func (d dataset) hosts() []string {
	var names []string
	for g := range d {
		if !slices.Contains(names, g.host) {
			names = append(names, g.host)
		}
	}
	slices.Sort(names)
	return names
}

func workloads() []workload {
	var out []workload
	for _, size := range sizes {
		for _, profile := range profiles {
			for _, scenario := range scenarios {
				out = append(out, workload{size, profile, scenario})
			}
		}
	}
	return out
}

// Require the same host set, job shapes and slot count across the matrix.
// Hosts may have different repetition counts. A single host/size pair must
// have the same complete rounds for every scenario, profile and variant.
func (d dataset) validate() (int, error) {
	if len(d) == 0 {
		return 0, errors.New("no samples")
	}
	type block struct{ host, size string }
	type shape struct {
		size string
		cold bool
	}
	counts := map[block]int{}
	jobs := map[shape]int{}
	seeded := map[[3]string]int64{}
	var slots, total int
	for _, host := range d.hosts() {
		for _, w := range workloads() {
			for _, v := range variants {
				g := group{host, w, v}
				s := d[g]
				if s == nil || len(s.values) == 0 {
					return 0, fmt.Errorf("missing series %+v", g)
				}
				if slots == 0 {
					slots = s.slots
				}
				b := block{host, w.size}
				if counts[b] == 0 {
					counts[b] = len(s.values)
				}
				k := shape{w.size, w.scenario == "compile"}
				if jobs[k] == 0 {
					jobs[k] = s.jobs
				}
				if slots != s.slots || counts[b] != len(s.values) || jobs[k] != s.jobs {
					return 0, fmt.Errorf("unmatched slot, job or repetition count for %+v", g)
				}
				for i := range len(s.values) {
					p, ok := s.values[i]
					if !ok {
						return 0, fmt.Errorf("missing %+v round %d", g, i)
					}
					// Both hit cases serve the same seeded objects. Fresh
					// compiles may have varying debug sections.
					if w.scenario == "client" || w.scenario == "worker" {
						key := [3]string{host, w.size, w.profile}
						if n := seeded[key]; n != 0 && n != p.bytes {
							return 0, fmt.Errorf("different seeded byte count for %+v round %d", g, i)
						}
						seeded[key] = p.bytes
					}
				}
				total += len(s.values)
			}
		}
	}
	return total, nil
}

type sample struct {
	Host       string `json:"host"`
	Large      *bool  `json:"large"`
	Tuned      *bool  `json:"tuned"`
	Scenario   string `json:"scenario"`
	Variant    string `json:"variant"`
	Round      *int   `json:"round"`
	Slots      int    `json:"slots"`
	Jobs       int    `json:"jobs"`
	ClientHits *int   `json:"client_hits"`
	WorkerHits *int   `json:"worker_hits"`
	Compiles   *int   `json:"compiles"`
	Bytes      int64  `json:"object_bytes"`
	Ready      int64  `json:"ready_us"`
	Wall       int64  `json:"wall_us"`
}

func (d dataset) loadJSON(in io.Reader, scope, size, profile string) error {
	rd := bufio.NewScanner(in)
	for line := 1; rd.Scan(); line++ {
		var r sample
		if err := json.Unmarshal(rd.Bytes(), &r); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		// Original small runs predate the two boolean fields. The input
		// filename supplies them only for the archived matrix.
		archive := size == "small" && r.Large == nil && r.Tuned == nil
		if r.Round == nil || (scope == "local") != (r.Host == "local") ||
			(!archive && (r.Large == nil || *r.Large != (size == "large") ||
				r.Tuned == nil || *r.Tuned != (profile == "tuned"))) {
			return fmt.Errorf("line %d: invalid or mismatched run metadata", line)
		}
		c, w, n := caseCounts(r.Scenario, r.Jobs)
		if r.ClientHits == nil || r.WorkerHits == nil || r.Compiles == nil ||
			*r.ClientHits != c || *r.WorkerHits != w || *r.Compiles != n {
			return fmt.Errorf("line %d: incorrect cache or compile counts", line)
		}
		g := group{r.Host, workload{size, profile, r.Scenario}, r.Variant}
		if err := d.add(g, r.Slots, r.Jobs, *r.Round, point{r.Bytes, r.Ready, r.Wall}); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
	}
	return rd.Err()
}

func pack(dir string) (dataset, error) {
	d := dataset{}
	for _, scope := range []string{"local", "fleet"} {
		for _, size := range sizes {
			for _, profile := range profiles {
				stem := "engine-" + scope
				if size == "large" {
					stem = "engine-large-" + scope + "-" + profile
				} else if profile == "tuned" {
					stem += "-tuned"
				}
				path := filepath.Join(dir, stem+".jsonl")
				f, err := os.Open(path)
				if err != nil {
					return nil, err
				}
				before := len(d)
				err = d.loadJSON(f, scope, size, profile)
				f.Close()
				if err != nil {
					return nil, fmt.Errorf("%s: %w", path, err)
				}
				if len(d) == before {
					return nil, fmt.Errorf("%s has no new series", path)
				}
			}
		}
	}
	return d, nil
}

func (d dataset) writeCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write(header); err != nil {
		return err
	}
	for _, host := range d.hosts() {
		for _, a := range workloads() {
			for _, v := range variants {
				s := d[group{host, a, v}]
				fields := []string{host, a.size, a.profile, a.scenario, v, strconv.Itoa(s.slots), strconv.Itoa(s.jobs)}
				var obj, ready, wall []string
				for i := range len(s.values) {
					p := s.values[i]
					obj = append(obj, strconv.FormatInt(p.bytes, 10))
					ready = append(ready, strconv.FormatInt(p.ready, 10))
					wall = append(wall, strconv.FormatInt(p.wall, 10))
				}
				fields = append(fields, strings.Join(obj, " "), strings.Join(ready, " "), strings.Join(wall, " "))
				if err := out.Write(fields); err != nil {
					return err
				}
			}
		}
	}
	out.Flush()
	return out.Error()
}

func readCSV(r io.Reader) (dataset, error) {
	in := csv.NewReader(r)
	cols, err := in.Read()
	if err != nil {
		return nil, err
	}
	if !slices.Equal(header, cols) {
		return nil, errors.New("wrong columns")
	}
	d := dataset{}
	for line := 2; ; line++ {
		row, err := in.Read()
		if err == io.EOF {
			return d, nil
		}
		if err != nil {
			return nil, err
		}
		g := group{row[0], workload{row[1], row[2], row[3]}, row[4]}
		slots, e1 := strconv.Atoi(row[5])
		jobs, e2 := strconv.Atoi(row[6])
		obj, ready, wall := strings.Fields(row[7]), strings.Fields(row[8]), strings.Fields(row[9])
		if e1 != nil || e2 != nil || len(wall) == 0 || len(ready) != len(wall) || len(obj) != len(wall) {
			return nil, fmt.Errorf("row %d: invalid counts or nonmatching series", line)
		}
		for i := range wall {
			b, e1 := strconv.ParseInt(obj[i], 10, 64)
			r, e2 := strconv.ParseInt(ready[i], 10, 64)
			w, e3 := strconv.ParseInt(wall[i], 10, 64)
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("row %d: invalid number", line)
			}
			if err := d.add(g, slots, jobs, i, point{b, r, w}); err != nil {
				return nil, fmt.Errorf("row %d: %w", line, err)
			}
		}
	}
}
