// Command toolbench checks and times the production Go fingerprint and a
// matching Zig implementation. Only disposable, private memo files are used.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"gust/internal/zig"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/toolbench [options]

OPTIONS
  -walk N   Warm metadata samples per build (default 60)
  -hash N   Full content samples per build (default 12)
  -json     Write checked raw nanosecond samples to stdout

EXAMPLES
  scripts/headless.sh go run ./scripts/toolbench           Compare both languages
  scripts/headless.sh go run ./scripts/toolbench -hash 4   Shorter rehash run
`

type variant struct {
	Name                               string
	bin, debug                         string
	Walk, Rehash, WalkWall, RehashWall []int64
}

type report struct {
	Go, Zig     string
	Files       int
	Bytes       int64
	Fingerprint string
	Variants    []variant
}

func run(ctx context.Context, args []string) error {
	if len(args) == 4 && args[0] == "--sample" {
		t := zig.Tool{Exe: args[1], Lib: args[2]}
		start := time.Now()
		id, err := t.Fingerprint(args[3])
		elapsed := time.Since(start)
		if err == nil {
			fmt.Println(elapsed.Nanoseconds(), id)
		}
		return err
	}
	f := flag.NewFlagSet("toolbench", flag.ContinueOnError)
	f.Usage = func() { fmt.Fprint(f.Output(), usage) }
	walk := f.Int("walk", 60, "")
	hash := f.Int("hash", 12, "")
	raw := f.Bool("json", false, "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *walk < 1 || *hash < 1 || *walk > 10000 || *hash > 10000 {
		return fmt.Errorf("expected sample counts from 1 to 10000")
	}
	if runtime.GOARCH != "amd64" || runtime.GOOS != "linux" {
		return fmt.Errorf("run on a Linux x86-64 host")
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "GOAMD64" && s.Value != "v1" {
				return fmt.Errorf("build toolbench with GOAMD64=v1 for a portable baseline")
			}
		}
	}
	if err := os.MkdirAll(".scratch/toolbench", 0700); err != nil {
		return err
	}
	base, err := filepath.Abs(".scratch/toolbench")
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	exe, err := exec.LookPath("zig")
	if err != nil {
		return err
	}
	tool, err := zig.Discover(ctx, exe, work)
	if err != nil {
		return err
	}
	if tool.Version != "0.17.1" {
		return fmt.Errorf("expected Zig 0.17.1, found %s", tool.Version)
	}
	r := report{Go: runtime.Version(), Zig: tool.Version}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	r.Variants = []variant{
		{Name: "Go default", bin: self},
		{Name: "Go masked", bin: self, debug: "cpu.sha=off,cpu.avx2=off"},
	}
	for _, cpu := range []string{"baseline", "baseline+sha+avx2"} {
		if cpu != "baseline" && !accelerated() {
			continue
		}
		bin := filepath.Join(work, "zig-"+cpu)
		cmd := exec.CommandContext(ctx, exe, "build-exe", "scripts/toolbench/fingerprint.zig", "-Osafe", "-fstrip", "-target", "x86_64-linux-musl", "-mcpu", cpu, "-femit-bin="+bin)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
		r.Variants = append(r.Variants, variant{Name: "Zig " + cpu, bin: bin})
	}
	if err := tool.WalkToolchain(func(_, _ string, st fs.FileInfo) error {
		r.Files++
		r.Bytes += st.Size()
		return nil
	}); err != nil {
		return err
	}
	id, err := measure(ctx, tool, work, r.Variants, *walk, *hash)
	if err != nil {
		return err
	}
	r.Fingerprint = id
	if *raw {
		return json.NewEncoder(os.Stdout).Encode(r)
	}
	fmt.Printf("Go %s   Zig %s   %d files   %.2f MiB\n", strings.TrimPrefix(r.Go, "go"), r.Zig, r.Files, float64(r.Bytes)/(1<<20))
	fmt.Printf("Verified fingerprint  %s\n", id)
	fmt.Printf("\nWARM WALK   %d samples per build\n", *walk)
	fmt.Printf("%-23s %10s %10s %12s\n", "BUILD", "P50 ms", "P95 ms", "WALL P50 ms")
	for _, v := range r.Variants {
		fmt.Printf("%-23s %10.3f %10.3f %12.3f\n", v.Name, pct(v.Walk, 50), pct(v.Walk, 95), pct(v.WalkWall, 50))
	}
	fmt.Printf("\nFULL REHASH   %d samples per build\n", *hash)
	fmt.Printf("%-23s %10s %10s %12s %10s\n", "BUILD", "P50 ms", "P95 ms", "WALL P50 ms", "MiB/s")
	for _, v := range r.Variants {
		ms := pct(v.Rehash, 50)
		fmt.Printf("%-23s %10.3f %10.3f %12.3f %10.1f\n", v.Name, ms, pct(v.Rehash, 95), pct(v.RehashWall, 50), float64(r.Bytes)/(1<<20)*1000/ms)
	}
	return nil
}

func pct(ns []int64, p int) float64 {
	sorted := slices.Clone(ns)
	slices.Sort(sorted)
	return float64(sorted[(p*len(ns)+99)/100-1]) / 1e6
}

// Opt in to a feature-specific executable only when every visible core can
// run it. Never execute a foreign architecture or unsupported build.
func accelerated() bool {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return false
	}
	found := false
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, _ := strings.Cut(line, ":")
		if strings.TrimSpace(k) != "flags" {
			continue
		}
		flags := strings.Fields(v)
		if !slices.Contains(flags, "sha_ni") || !slices.Contains(flags, "avx2") {
			return false
		}
		found = true
	}
	return found
}

func measure(ctx context.Context, t zig.Tool, cache string, variants []variant, walk, hash int) (string, error) {
	id, err := t.Fingerprint(cache)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "support", "fingerprints")
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(files) != 1 {
		return "", fmt.Errorf("expected one reference fingerprint")
	}
	key := files[0].Name()
	memo := filepath.Join(dir, key)
	sample := func(v *variant, expected string, rehash bool) (int64, int64, error) {
		if rehash {
			if err := os.Remove(memo); err != nil {
				return 0, 0, err
			}
		}
		cmd := exec.CommandContext(ctx, v.bin, "--sample", t.Exe, t.Lib, cache)
		cmd.Env = append(os.Environ(), "GODEBUG="+v.debug)
		cmd.Stderr = os.Stderr
		start := time.Now()
		out, err := cmd.Output()
		wall := time.Since(start).Nanoseconds()
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %w", v.Name, err)
		}
		num, got, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
		ns, err := strconv.ParseInt(num, 10, 64)
		if err != nil || ns <= 0 || ns > wall || got != expected {
			return 0, 0, fmt.Errorf("%s: unexpected timing or content digest %q", v.Name, out)
		}
		after, err := os.ReadDir(dir)
		if err != nil {
			return 0, 0, err
		}
		if len(after) != 1 || after[0].Name() != key {
			return 0, 0, fmt.Errorf("%s: metadata coverage differs", v.Name)
		}
		state, err := os.ReadFile(memo)
		if err != nil || !bytes.Equal(state, []byte(expected)) {
			return 0, 0, fmt.Errorf("%s: invalid memo after sample", v.Name)
		}
		return ns, wall, nil
	}
	// Prime the page cache and require each implementation to compute the
	// reference key without a memo, then prove it reads the memo on a hit.
	for i := range variants {
		v := &variants[i]
		if _, _, err := sample(v, id, true); err != nil {
			return "", err
		}
		sentinel := strings.Repeat("a", 64)
		if err := os.WriteFile(memo, []byte(sentinel), 0600); err != nil {
			return "", err
		}
		if _, _, err := sample(v, sentinel, false); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(memo, []byte(id), 0600); err != nil {
		return "", err
	}
	// Rotate the first candidate each round to spread out transient load.
	for i := range walk + hash {
		rehash := i >= walk
		for j := range variants {
			v := &variants[(i+j)%len(variants)]
			ns, wall, err := sample(v, id, rehash)
			if err != nil {
				return "", err
			}
			if rehash {
				v.Rehash = append(v.Rehash, ns)
				v.RehashWall = append(v.RehashWall, wall)
			} else {
				v.Walk = append(v.Walk, ns)
				v.WalkWall = append(v.WalkWall, wall)
			}
		}
	}
	return id, nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, "toolbench:", err)
		os.Exit(1)
	}
}
