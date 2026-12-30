// Command codecbench measures the file verification and transfer components of
// the matched engines. No connections are opened. Link costs are estimates.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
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
	"strconv"
	"strings"
	"time"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/codecbench [options] [files...]

INPUTS
  Default     Gust, a Zig debug object, the shim source and Zig's Build.zig
  files       Use the specified files instead of the defaults

OPTIONS
  --go PATH         Go engine (bin/engine-go)
  --go-reuse        Also measure gzip with a reused Go writer
  --zig PATH        Zig engine (bin/engine-zig)
  --zig-tuned PATH  Also test a Zig build requiring SHA and AVX2
  --gust PATH       Stripped Gust executable (bin/gust)
  --samples N       Paired samples per task and engine (8)
  --mib N           Target MiB of extra work per batch (32)
  --mbps N          Model this link bandwidth in decimal Mbit/s (100)
  --json            Include raw sample times and file digests

EXAMPLES
  scripts/headless.sh go run ./scripts/codecbench               Run all fixtures
  scripts/headless.sh go run ./scripts/codecbench --json go.mod  Use one input
`

type engine struct {
	Name, SHA256 string
	Reuse        bool
	path         string
}

type sample struct {
	OneNS, BatchNS int64
}

func (s sample) delta() float64 { return float64(s.BatchNS - s.OneNS) }

type row struct {
	File, Engine, SHA256           string
	Bytes, GzipBytes, HashN, GzipN int
	Hash, Gzip                     []sample
	Decode                         []int64
	HashUS, GzipUS, DecodeUS       float64
	HashP90US, GzipP90US           float64
	RawMS, TransferMS              float64
}

func median[T int64 | float64](values []T) float64 {
	s := slices.Clone(values)
	slices.Sort(s)
	return (float64(s[(len(s)-1)/2]) + float64(s[len(s)/2])) / 2
}

// Both timings include launch and the last result. Subtract within each pair
// before taking the median. Do not hide noise by clipping negative samples.
func perItem(samples []sample, n int) (p50, p90 float64) {
	deltas := make([]float64, len(samples))
	for i, pair := range samples {
		deltas[i] = pair.delta() / float64(n) / 1000
	}
	slices.Sort(deltas)
	return median(deltas), deltas[(len(deltas)*9+9)/10-1]
}

func (r *row) summarize(mbps float64) error {
	if r.HashN != 0 {
		r.HashUS, r.HashP90US = perItem(r.Hash, r.HashN)
	}
	r.GzipUS, r.GzipP90US = perItem(r.Gzip, r.GzipN)
	r.DecodeUS = median(r.Decode) / 1000
	if (r.HashN != 0 && r.HashUS <= 0) || r.GzipUS <= 0 {
		return errors.New("nonpositive median, increase --samples or --mib")
	}
	r.RawMS = float64(r.Bytes) * 0.008 / mbps
	r.TransferMS = float64(r.GzipBytes)*0.008/mbps + (r.GzipUS+r.DecodeUS)/1000
	return nil
}

// Validate exactly one member, including its trailer, against the original.
// A scratch buffer keeps allocation of the uncompressed file outside timing.
func decode(payload, want, scratch []byte) (time.Duration, error) {
	raw := bytes.NewReader(payload)
	start := time.Now()
	z, err := gzip.NewReader(raw)
	if err != nil {
		return 0, err
	}
	z.Multistream(false)
	if _, err := io.ReadFull(z, scratch[:len(want)]); err != nil {
		return 0, err
	}
	// Require a *clean* end. A truncated checksum also yields exactly len(want)
	// bytes but returns io.ErrUnexpectedEOF on the next read.
	if n, err := z.Read(scratch[len(want):]); n != 0 || err != io.EOF {
		return 0, fmt.Errorf("bad gzip length or trailer, extra bytes %d, error %v", n, err)
	}
	if err := z.Close(); err != nil {
		return 0, err
	}
	elapsed := time.Since(start)
	if raw.Len() != 0 || !bytes.Equal(scratch[:len(want)], want) {
		return 0, errors.New("incorrect gzip content or trailing bytes")
	}
	return elapsed, nil
}

type invokeFunc func(context.Context, engine, string, string, int) ([]byte, time.Duration, error)

func invoke(ctx context.Context, e engine, op, file string, count int) ([]byte, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.path, op, file, strconv.Itoa(count))
	cmd.Env = []string{"LC_ALL=C", "GOMAXPROCS=1"}
	start := time.Now()
	out, err := cmd.Output()
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, 0, fmt.Errorf("%w %.320s", err, exit.Stderr)
	}
	return out, elapsed, err
}

func measure(ctx context.Context, engines []engine, file string, samples, mib int, mbps float64, call invokeFunc) ([]row, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty input")
	}
	digest := sha256.Sum256(data)
	scratch := make([]byte, len(data)+1)
	rows := make([]row, len(engines))
	count := max(2, ((mib<<20)+len(data)-1)/len(data))
	for i, e := range engines {
		rows[i] = row{File: filepath.Base(file), Engine: e.Name, SHA256: fmt.Sprintf("%x", digest), Bytes: len(data), HashN: min(4096, count), GzipN: min(128, count)}
		if e.Reuse {
			rows[i].HashN = 0
		}
	}
	for _, op := range []string{"hash", "gzip"} {
		active := len(engines)
		if op == "hash" && engines[active-1].Reuse {
			active--
		}
		for sampleIdx := -1; sampleIdx < samples; sampleIdx++ {
			for j := range active {
				i := (j + sampleIdx + active) % active
				r, e := &rows[i], engines[i]
				codec := op
				if e.Reuse {
					codec = "gzip-reuse"
				}
				repeats, results := r.HashN, &r.Hash
				if op == "gzip" {
					repeats, results = r.GzipN, &r.Gzip
				}
				// Warm each executable and the filesystem once, then alternate
				// the order of the baseline and the larger batch.
				counts := []int{1, 1 + repeats}
				if sampleIdx < 0 {
					counts = counts[:1]
				} else if sampleIdx%2 == 1 {
					slices.Reverse(counts)
				}
				var pair sample
				for _, n := range counts {
					out, elapsed, err := call(ctx, e, codec, file, n)
					if err != nil {
						return nil, fmt.Errorf("%s %s x%d: %w", e.Name, op, n, err)
					}
					if op == "hash" {
						if !bytes.Equal(out, digest[:]) {
							return nil, fmt.Errorf("%s hash x%d: digest mismatch", e.Name, n)
						}
					} else {
						d, err := decode(out, data, scratch)
						if err != nil {
							return nil, fmt.Errorf("%s gzip x%d: %w", e.Name, n, err)
						}
						if r.GzipBytes != 0 && r.GzipBytes != len(out) {
							return nil, fmt.Errorf("%s gzip size changed", e.Name)
						}
						r.GzipBytes = len(out)
						if sampleIdx >= 0 {
							r.Decode = append(r.Decode, d.Nanoseconds())
						}
					}
					if n == 1 {
						pair.OneNS = elapsed.Nanoseconds()
					} else {
						pair.BatchNS = elapsed.Nanoseconds()
					}
				}
				if sampleIdx >= 0 {
					*results = append(*results, pair)
				}
			}
		}
	}
	for i := range rows {
		if err := rows[i].summarize(mbps); err != nil {
			return nil, fmt.Errorf("%s: %w", rows[i].Engine, err)
		}
	}
	return rows, nil
}

func hostFeatures(data string) bool {
	found := false
	for line := range strings.SplitSeq(data, "\n") {
		k, v, _ := strings.Cut(line, ":")
		if strings.TrimSpace(k) != "flags" {
			continue
		}
		flags := strings.Fields(v)
		if !slices.Contains(flags, "avx2") || !slices.Contains(flags, "sha_ni") {
			return false
		}
		found = true
	}
	return found
}

func defaults(ctx context.Context, gust, dir string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "zig", "env").Output()
	if err != nil {
		return nil, err
	}
	var std string
	for line := range strings.SplitSeq(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), ".std_dir = "); ok {
			std, err = strconv.Unquote(strings.TrimSuffix(v, ","))
			if err != nil {
				return nil, err
			}
			break
		}
	}
	if std == "" {
		return nil, errors.New("missing std_dir in zig env")
	}
	obj := filepath.Join(dir, "north.o")
	cmd := exec.CommandContext(ctx, "zig", "build-obj", "-j2", "-Odebug", "-target", "x86_64-linux-musl", "-mcpu", "baseline", "-Mroot=examples/zig/src/north.zig", "--cache-dir", filepath.Join(dir, "cache"), "-femit-bin="+obj)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build debug fixture: %w %.320s", err, out)
	}
	for _, name := range []string{gust, obj} {
		f, err := elf.Open(name)
		if err != nil {
			return nil, err
		}
		f.Close()
		if (f.Section(".debug_info") != nil) != (name == obj) {
			return nil, fmt.Errorf("unexpected debug sections in %s", name)
		}
	}
	return []string{gust, obj, "internal/shim/shim.zig", filepath.Join(std, "Build.zig")}, nil
}

func run(args []string, w io.Writer) error {
	f := flag.NewFlagSet("codecbench", flag.ContinueOnError)
	f.Usage = func() { fmt.Fprint(f.Output(), usage) }
	goExe := f.String("go", "bin/engine-go", "")
	reuse := f.Bool("go-reuse", false, "")
	zigExe := f.String("zig", "bin/engine-zig", "")
	tuned := f.String("zig-tuned", "", "")
	gust := f.String("gust", "bin/gust", "")
	samples := f.Int("samples", 8, "")
	mib := f.Int("mib", 32, "")
	mbps := f.Float64("mbps", 100, "")
	asJSON := f.Bool("json", false, "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *samples < 2 || *samples > 100 || *mib < 1 || *mib > 1024 || *mbps <= 0 || math.IsInf(*mbps, 0) || math.IsNaN(*mbps) {
		return errors.New("need 2–100 samples, 1–1024 MiB and positive finite Mbit/s")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("codecbench requires Linux x86-64")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	engines := []engine{{Name: "Go", path: *goExe}, {Name: "Zig", path: *zigExe}}
	if *tuned != "" {
		info, err := os.ReadFile("/proc/cpuinfo")
		if err != nil || !hostFeatures(string(info)) {
			return errors.New("--zig-tuned needs AVX2 and SHA on every CPU")
		}
		engines = append(engines, engine{Name: "Zig+SHA", path: *tuned})
	}
	if *reuse {
		engines = append(engines, engine{Name: "GoReset", path: *goExe, Reuse: true})
	}
	for i, e := range engines {
		path, err := filepath.Abs(e.path)
		if err != nil {
			return err
		}
		binary, err := elf.Open(path)
		if err != nil {
			return err
		}
		binary.Close()
		if binary.Machine != elf.EM_X86_64 {
			return fmt.Errorf("%s is not native x86-64", e.Name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		engines[i].path, engines[i].SHA256 = path, fmt.Sprintf("%x", sha256.Sum256(data))
	}
	dir, err := os.MkdirTemp("", "gust-codecs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	files := f.Args()
	if len(files) == 0 {
		files, err = defaults(ctx, *gust, dir)
		if err != nil {
			return err
		}
	}
	var all []row
	for _, file := range files {
		file, err = filepath.Abs(file)
		if err != nil {
			return err
		}
		rows, err := measure(ctx, engines, file, *samples, *mib, *mbps, invoke)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		all = append(all, rows...)
	}
	if *asJSON {
		return json.NewEncoder(w).Encode(struct {
			Samples, MiB int
			Mbps         float64
			Engines      []engine
			Results      []row
		}{*samples, *mib, *mbps, engines, all})
	}
	fmt.Fprintf(w, "MEDIANS  %d pairs of 1 and N+1 iterations per engine\n\n", *samples)
	fmt.Fprintln(w, "FILE          ENGINE    HASH N  GZIP N     HASH us     GZIP us   DECODE us")
	for _, r := range all {
		h := fmt.Sprintf("%.2f", r.HashUS)
		if r.HashN == 0 {
			h = "-"
		}
		fmt.Fprintf(w, "%-12s  %-8s  %6d  %6d  %10s  %10.2f  %10.2f\n", r.File, r.Engine, r.HashN, r.GzipN, h, r.GzipUS, r.DecodeUS)
	}
	fmt.Fprintln(w, "\nP90  Per-file time in the slower batches")
	fmt.Fprintln(w, "FILE          ENGINE       HASH us     GZIP us")
	for _, r := range all {
		h := fmt.Sprintf("%.2f", r.HashP90US)
		if r.HashN == 0 {
			h = "-"
		}
		fmt.Fprintf(w, "%-12s  %-8s  %10s  %10.2f\n", r.File, r.Engine, h, r.GzipP90US)
	}
	fmt.Fprintf(w, "\nTRANSFER MODEL  %.1f Mbit/s, encode + wire + Go decode in series\n\n", *mbps)
	fmt.Fprintln(w, "FILE          ENGINE         BYTES  COMPRESSED      RAW ms     GZIP ms")
	for _, r := range all {
		fmt.Fprintf(w, "%-12s  %-8s  %10d  %10d  %10.3f  %10.3f\n", r.File, r.Engine, r.Bytes, r.GzipBytes, r.RawMS, r.TransferMS)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "codecbench:", err)
		os.Exit(1)
	}
}
