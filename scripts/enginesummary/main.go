package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

const usage = `USAGE
  enginesummary [options]

OPTIONS
  -data PATH    Read the compact CSV or write it with -pack
  -pack DIR     Validate all eight enginebench logs and save the CSV
  -view NAME    Select summary, effects, variants, hosts or check
  -metric NAME  Select wall (default), ready or after

METRICS
  wall          From coordinator launch to exit
  ready         From launch to the coordinator's READY signal
  after         From READY through worker and coordinator shutdown

VIEWS
  summary      Key designs and paired component effects (default)
  effects      Paired savings and ranges across hosts
  variants     All eight designs, balanced by host
  hosts        All eight designs, one table per host
  check        Verify completeness and counts only

EXAMPLES
  scripts/headless.sh go run ./scripts/enginesummary                 Compare roles
  scripts/headless.sh go run ./scripts/enginesummary -view hosts     Inspect hosts
  scripts/headless.sh go run ./scripts/enginesummary -pack .scratch  Save the runs
`

func median(values []float64) float64 {
	slices.Sort(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}

type metric struct {
	label string
	us    func(point) int64
}

var metrics = map[string]metric{
	"wall":  {"Coordinator launch to exit", func(p point) int64 { return p.wall }},
	"ready": {"Coordinator launch to READY", func(p point) int64 { return p.ready }},
	"after": {"Coordinator READY to exit", func(p point) int64 { return p.wall - p.ready }},
}

func (m metric) elapsed(s *series) float64 {
	times := make([]float64, len(s.values))
	for i, p := range s.values {
		times[i] = float64(m.us(p)) / 1000
	}
	return median(times)
}

// Positive means Zig reduced elapsed time. Compare within each round
// because execution order rotates by round.
func (m metric) saving(a, b *series) float64 {
	deltas := make([]float64, len(a.values))
	for i, p := range a.values {
		deltas[i] = 100 * (1 - float64(m.us(b.values[i]))/float64(m.us(p)))
	}
	return median(deltas)
}

func (d dataset) toggle(host string, w workload, pos int, m metric) float64 {
	var contexts []float64
	for _, v := range variants {
		if v[pos] != 'G' {
			continue
		}
		twin := v[:pos] + "Z" + v[pos+1:]
		contexts = append(contexts, m.saving(d[group{host, w, v}], d[group{host, w, twin}]))
	}
	return median(contexts)
}

func percent(p float64) string {
	if p > -0.05 && p < 0.05 {
		return "0.0%"
	}
	return fmt.Sprintf("%+.1f%%", p)
}

func (d dataset) table(out io.Writer, label string, hosts []string, view string, clock metric) {
	fmt.Fprintf(out, "\n%s\n", label)
	switch view {
	case "summary":
		fmt.Fprintf(out, "%-9s %-5s %-7s %4s %7s %7s %7s %7s %7s %7s\n", "PROFILE", "SIZE", "CASE", "JOBS", "GGG", "ZGG", "ZZZ", "SHIM", "COORD", "WORKER")
	case "effects":
		fmt.Fprintf(out, "%-10s %-8s %-8s %-14s %10s %10s %10s\n", "PROFILE", "SIZE", "CASE", "ROLE", "MEDIAN", "LOW", "HIGH")
	default:
		fmt.Fprintf(out, "%-9s %-5s %-7s", "PROFILE", "SIZE", "CASE")
		for _, v := range variants {
			fmt.Fprintf(out, " %7s", v)
		}
		fmt.Fprintln(out)
	}
	for _, w := range workloads() {
		jobs := d[group{hosts[0], w, variants[0]}].jobs
		labels := []string{"shim", "coordinator", "worker"}
		if view == "summary" {
			fmt.Fprintf(out, "%-9s %-5s %-7s %4d", w.profile, w.size, w.scenario, jobs)
		}
		if view != "effects" {
			show := variants
			if view == "summary" {
				show = []string{"GGG", "ZGG", "ZZZ"}
			} else {
				fmt.Fprintf(out, "%-9s %-5s %-7s", w.profile, w.size, w.scenario)
			}
			for _, v := range show {
				var times []float64
				for _, host := range hosts {
					times = append(times, clock.elapsed(d[group{host, w, v}]))
				}
				fmt.Fprintf(out, " %7.1f", median(times))
			}
		}
		if view == "summary" || view == "effects" {
			for i, role := range labels {
				var effects []float64
				for _, host := range hosts {
					effects = append(effects, d.toggle(host, w, i, clock))
				}
				m := median(effects)
				if view == "effects" {
					fmt.Fprintf(out, "%-10s %-8s %-8s %-14s %10s %10s %10s\n", w.profile, w.size, w.scenario, role, percent(m), percent(effects[0]), percent(effects[len(effects)-1]))
				} else {
					fmt.Fprintf(out, " %7s", percent(m))
				}
			}
		}
		if view != "effects" {
			fmt.Fprintln(out)
		}
	}
}

func (d dataset) report(out io.Writer, view string, total int, clock metric) {
	hosts := d.hosts()
	fmt.Fprintf(out, "VERIFIED   %d runs   %d groups   %d hosts\n", total, len(d), len(hosts))
	if view == "check" {
		var client, worker, compiles int
		var bytes int64
		for g, s := range d {
			c, w, n := caseCounts(g.scenario, s.jobs)
			client += c * len(s.values)
			worker += w * len(s.values)
			compiles += n * len(s.values)
			for _, p := range s.values {
				bytes += p.bytes
			}
		}
		fmt.Fprintf(out, "ACTIONS    %d total   %d object bytes\n", client+worker+compiles, bytes)
		fmt.Fprintf(out, "           %d client hits   %d worker hits   %d compiles\n", client, worker, compiles)
		return
	}
	fmt.Fprintf(out, "\nTIMING\n  %s in milliseconds.\n  Each time is the median of the per-host medians.\n  Three letters give shim, coordinator and worker in order.\n  G is Go and Z is Zig.\n", clock.label)
	if view == "summary" || view == "effects" {
		fmt.Fprintln(out, "\nPAIRED SAVINGS\n  Positive means less time with Zig in that role. Hold the other two\n  roles fixed. Take medians by round, then context, then host.")
		if view == "effects" {
			fmt.Fprintln(out, "  Low and high are host medians at the ends of the observed range.")
		}
	}
	if view == "hosts" {
		for _, host := range hosts {
			d.table(out, host, []string{host}, view, clock)
		}
		return
	}
	if i := slices.Index(hosts, "local"); i >= 0 {
		d.table(out, "WORKSTATION", []string{"local"}, view, clock)
		hosts = slices.Delete(hosts, i, i+1)
	}
	if len(hosts) > 0 {
		d.table(out, fmt.Sprintf("FLEET   %d VMs", len(hosts)), hosts, view, clock)
	}
}

func save(path string, d dataset) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".engine-data-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = d.writeCSV(f); err == nil {
		err = f.Chmod(0644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func run(path, dir, view, timing string, out io.Writer) error {
	if !slices.Contains([]string{"summary", "effects", "variants", "hosts", "check"}, view) {
		return fmt.Errorf("unknown view %q", view)
	}
	clock, ok := metrics[timing]
	if !ok {
		return fmt.Errorf("unknown metric %q", timing)
	}
	var d dataset
	var err error
	if dir != "" {
		d, err = pack(dir)
	} else {
		var file *os.File
		file, err = os.Open(path)
		if err == nil {
			d, err = readCSV(file)
			file.Close()
		}
	}
	if err != nil {
		return err
	}
	total, err := d.validate()
	if err != nil {
		return err
	}
	if dir != "" {
		if err := save(path, d); err != nil {
			return err
		}
	}
	d.report(out, view, total, clock)
	return nil
}

func main() {
	flag.Usage = func() { fmt.Fprint(flag.CommandLine.Output(), usage) }
	path := flag.String("data", "docs/reports/engine-data.csv", "data file")
	dir := flag.String("pack", "", "enginebench logs")
	view := flag.String("view", "summary", "table")
	timing := flag.String("metric", "wall", "time interval")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*path, *dir, *view, *timing, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "enginesummary:", err)
		os.Exit(1)
	}
}
