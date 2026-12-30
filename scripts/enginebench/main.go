// Command enginebench independently verifies all combinations of the production
// Go and Zig shims with two matched implementations of the compile/cache path.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type config struct {
	dir, host, variants, scenarios, output, analyze string
	n, jobs, cold, slots                            int
	tuned, fleet, large, network                    bool
}

func options() config {
	var c config
	flag.StringVar(&c.dir, "bin", "bin", "directory containing the five test binaries")
	flag.StringVar(&c.host, "host", "local", "label for samples")
	flag.StringVar(&c.variants, "variants", all, "shim/coordinator/worker combinations (G or Z)")
	flag.StringVar(&c.scenarios, "cases", "client,worker,partial,compile", "cache and compile cases")
	flag.StringVar(&c.output, "out", "", "save checked JSON lines in a new file")
	flag.StringVar(&c.analyze, "analyze", "", "read a saved result without compiling")
	flag.IntVar(&c.n, "samples", 8, "timed repetitions per case and combination")
	flag.IntVar(&c.jobs, "jobs", 32, "jobs for cached and partial builds")
	flag.IntVar(&c.cold, "cold", 4, "jobs for cold compilation")
	flag.IntVar(&c.slots, "slots", 4, "concurrent shim and worker limit")
	flag.BoolVar(&c.large, "large", false, "exercise the runtime safety code in larger debug objects")
	flag.BoolVar(&c.tuned, "tuned", false, "use Zig binaries with SHA and AVX2 support")
	flag.BoolVar(&c.network, "network", false, "run both worker engines on enrolled sessions over persistent streams")
	flag.BoolVar(&c.fleet, "fleet", false, "run independently on each enrolled Sortie worker")
	flag.Parse()
	return c
}

func (c config) validate() error {
	if c.slots < 1 || c.slots > 32 || c.jobs < 2 || c.jobs > 256 || c.cold < 1 || c.cold > c.jobs || c.n < 1 || c.n > 128 {
		return errors.New("expected slots 1–32, jobs 2–256, cold 1–jobs and samples 1–128")
	}
	seen := map[string]bool{}
	for _, v := range strings.Split(c.variants, ",") {
		if seen[v] || !slices.Contains(strings.Split(all, ","), v) {
			return fmt.Errorf("unknown or duplicate combination %q", v)
		}
		seen[v] = true
	}
	for _, v := range strings.Split(c.scenarios, ",") {
		if seen[v] || !slices.Contains([]string{"client", "worker", "partial", "compile"}, v) {
			return fmt.Errorf("unknown or duplicate case %q", v)
		}
		seen[v] = true
	}
	return nil
}

func (c config) paths(root string) (map[string]string, error) {
	dir, err := filepath.Abs(c.dir)
	if err != nil {
		return nil, err
	}
	bins := map[string]string{
		"G": filepath.Join(dir, "engine-go"), "Z": filepath.Join(dir, "engine-zig"),
		"shimG": filepath.Join(root, "zig"), "shimZ": filepath.Join(dir, "zig-shim"),
	}
	if c.tuned {
		cpu, err := os.ReadFile("/proc/cpuinfo")
		if err != nil || !hasFeatures(string(cpu)) {
			return nil, errors.New("tuned build requires SHA and AVX2 on every CPU")
		}
		bins["Z"] += "-tuned"
	}
	if err := os.Symlink(filepath.Join(dir, "gust"), bins["shimG"]); err != nil {
		return nil, err
	}
	for key, path := range bins {
		if !strings.Contains(c.variants, key[len(key)-1:]) {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			return nil, fmt.Errorf("missing executable %s", path)
		}
	}
	return bins, nil
}

func hasFeatures(cpu string) bool {
	seen := false
	for s := range strings.SplitSeq(cpu, "\n") {
		if !strings.HasPrefix(s, "flags") {
			continue
		}
		fields := strings.Fields(s)
		if !slices.Contains(fields, "sha_ni") || !slices.Contains(fields, "avx2") {
			return false
		}
		seen = true
	}
	return seen
}

func (c config) local(ctx context.Context, add func(sample) error) (retErr error) {
	b, err := exec.CommandContext(ctx, "zig", "version").Output()
	if err != nil || strings.TrimSpace(string(b)) != version {
		return fmt.Errorf("expected Zig %s", version)
	}
	root, err := os.MkdirTemp("", "gust-pipeline-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	bins, err := c.paths(root)
	if err != nil {
		return err
	}
	s := suite{root: root, bins: bins, slots: c.slots, large: c.large}
	if err := s.prepare(ctx, c.jobs); err != nil {
		return err
	}
	if c.network {
		closeAll, err := s.openLinks(ctx)
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, closeAll()) }()
		c.host = "network"
	}
	variants := strings.Split(c.variants, ",")
	for _, p := range cases(c.jobs, c.cold) {
		if !slices.Contains(strings.Split(c.scenarios, ","), p.label) {
			continue
		}
		// Warm up every variant, then rotate the first variant at every
		// repetition so equal-size batches get balanced time positions.
		for r := -1; r < c.n; r++ {
			for i := range variants {
				v := variant(variants[(i+max(r, 0))%len(variants)])
				m, err := s.attempt(ctx, v, p, r)
				if err != nil {
					return fmt.Errorf("%s %s round %d: %w", p.label, v, r, err)
				}
				if r < 0 {
					continue
				}
				m.Host = c.host
				m.Large, m.Tuned = c.large, c.tuned
				if err := add(m); err != nil {
					return err
				}
			}
		}
		fmt.Fprintf(os.Stderr, "verified %s %s, %d timed runs\n", c.host, p.label, c.n*len(variants))
	}
	return nil
}

func median(values []float64, p float64) float64 {
	a := slices.Clone(values)
	slices.Sort(a)
	i := float64(len(a)-1) * p
	lo, hi := int(math.Floor(i)), int(math.Ceil(i))
	return a[lo] + (a[hi]-a[lo])*(i-float64(lo))
}

func summarize(data []sample) {
	fmt.Printf("\n%-14s %-10s %-5s %6s %6s %10s %10s %10s\n", "HOST", "SCENARIO", "S/C/W", "JOBS", "N", "P50 ms", "P95 ms", "READY ms")
	type key struct {
		host, label string
		v           variant
		n           int
	}
	type group struct{ wall, ready []float64 }
	groups := map[key]*group{}
	var keys []key
	for _, r := range data {
		k := key{r.Host, r.Scenario, r.Variant, r.Jobs}
		if groups[k] == nil {
			groups[k] = &group{}
			keys = append(keys, k)
		}
		g := groups[k]
		g.wall = append(g.wall, float64(r.WallUS)/1e3)
		g.ready = append(g.ready, float64(r.ReadyUS)/1e3)
	}
	slices.SortFunc(keys, func(a, b key) int {
		return strings.Compare(a.host+"/"+a.label+"/"+string(a.v), b.host+"/"+b.label+"/"+string(b.v))
	})
	for _, k := range keys {
		g := groups[k]
		fmt.Printf("%-14s %-10s %-5s %6d %6d %10.3f %10.3f %10.3f\n", k.host, k.label, k.v, k.n, len(g.wall), median(g.wall, 0.5), median(g.wall, 0.95), median(g.ready, 0.5))
	}
}

func readData(r io.Reader) ([]sample, error) {
	var out []sample
	type key struct {
		host, scenario string
		v              variant
		round          int
	}
	seen := map[key]bool{}
	scan := bufio.NewScanner(r)
	for scan.Scan() {
		var m sample
		if err := json.Unmarshal(scan.Bytes(), &m); err != nil {
			return nil, err
		}
		k := key{m.Host, m.Scenario, m.Variant, m.Round}
		valid := false
		for _, p := range cases(m.Jobs, m.Jobs) {
			if p.label == m.Scenario && p.client == m.ClientHits && p.worker == m.WorkerHits &&
				m.Compiles == p.count-p.client-p.worker {
				valid = true
			}
		}
		if !valid || m.Host == "" || m.Jobs < 1 || m.Slots < 1 || m.Round < 0 || m.ReadyUS <= 0 ||
			m.WallUS <= m.ReadyUS || m.Bytes <= 0 || !slices.Contains(strings.Split(all, ","), string(m.Variant)) || seen[k] {
			return nil, fmt.Errorf("invalid or duplicate sample on line %d", len(out)+1)
		}
		if len(out) > 0 && (m.Tuned != out[0].Tuned || m.Large != out[0].Large || m.Slots != out[0].Slots) {
			return nil, errors.New("each file must use one CPU profile, object size and slot count")
		}
		seen[k] = true
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("missing benchmark data")
	}
	return out, scan.Err()
}

func run(ctx context.Context, c config) error {
	if c.analyze != "" {
		input, err := os.Open(c.analyze)
		if err != nil {
			return err
		}
		defer input.Close()
		data, err := readData(input)
		if err != nil {
			return err
		}
		summarize(data)
		return nil
	}
	if c.network {
		if c.fleet || c.tuned || c.large || c.jobs != c.slots {
			return errors.New("network requires one small job per configured slot and baseline binaries")
		}
		c.scenarios = "worker,compile"
	}
	if err := c.validate(); err != nil {
		return err
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("requires Linux x86-64")
	}
	var out io.Writer = io.Discard
	if c.output == "-" {
		out = os.Stdout
	} else if c.output != "" {
		f, err := os.OpenFile(c.output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	var data []sample
	enc := json.NewEncoder(out)
	add := func(m sample) error { data = append(data, m); return enc.Encode(m) }
	var err error
	if c.fleet {
		err = c.remote(ctx, add)
	} else {
		err = c.local(ctx, add)
	}
	if err != nil {
		return err
	}
	if c.output != "-" {
		summarize(data)
	}
	return nil
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "worker" && os.Getenv("GUST_BENCH_BRIDGE") != "" {
		if err := bridge(os.Getenv("GUST_BENCH_BRIDGE"), os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if err := run(ctx, options()); err != nil {
		fmt.Fprintln(os.Stderr, "enginebench:", err)
		os.Exit(1)
	}
}
