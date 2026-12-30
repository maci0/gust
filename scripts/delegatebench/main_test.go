package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBalancedOrder(t *testing.T) {
	var counts [3][3]int
	seen := map[[3]int]bool{}
	for i, row := range order {
		if seen[row] {
			t.Fatal("repeated order", row)
		}
		seen[row] = true
		var present [3]bool
		for j, v := range row {
			if present[v] || order[i^1][2-j] != v {
				t.Fatal("missing reversal or duplicate", row)
			}
			present[v] = true
			counts[j][v]++
		}
	}
	for _, row := range counts {
		if row != [3]int{2, 2, 2} {
			t.Fatal("unbalanced positions", counts)
		}
	}
}

func TestCounterParsing(t *testing.T) {
	c, err := parseCStats([]byte("cache_miss 3\ndirect_cache_hit 5\nlocal_storage_hit 9\npreprocessed_cache_hit 4\n"))
	if err != nil || c != (counters{9, 3}) {
		t.Fatal(c, err)
	}
	if _, err := parseCStats([]byte("direct_cache_hit 12")); err == nil {
		t.Fatal("accepted incomplete ccache stats")
	}
	c, err = parseRustStats([]byte(`{"stats":{"cache_hits":{"counts":{"Rust":5,"C/C++":4}},"cache_misses":{"counts":{"Rust":2}}}}`))
	if err != nil || c != (counters{5, 2}) {
		t.Fatal(c, err)
	}
	if _, err := parseRustStats([]byte(`{"stats":{}}`)); err == nil {
		t.Fatal("accepted missing sccache counters")
	}
}

func TestPairedReport(t *testing.T) {
	var rows []sample
	for i, walls := range [][3]int64{{500, 1000, 3000}, {500, 10000, 1000}, {500, 100000, 10000}} {
		for v, wall := range walls {
			rows = append(rows, sample{Variant: names[v], Round: i, Wall: wall, Tool: "cargo", Mode: "recording"})
		}
	}
	var out bytes.Buffer
	report(&out, rows)
	if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), "candidate 3 3.000 10.000 -9.000") {
		t.Fatal(out.String())
	}
}

// A minimal test launcher allows the recording paths to run without a Gust
// build, an installed cache, a Rust toolchain or a network connection.
const launcher = `#!/bin/sh
set -eu
test -z "${DISTCC_HOSTS-}"
test -z "${RUSTC_WRAPPER-}"
case "$1" in
  make)
    export CC="ccache $(command -v cc)" CXX="ccache $(command -v c++)"
    ;;
  cargo)
    export RUSTC_WRAPPER="$(command -v sccache)"
    ;;
esac
if [ "${GUST_TRACE-}" = 1 ]; then
  printf 'gust: ccache sccache\n' >&2
fi
exec "$@"
`

func setup(t *testing.T) config {
	t.Helper()
	t.Setenv("DISTCC_HOSTS", "unused")
	t.Setenv("RUSTC_WRAPPER", "invalid")
	root := t.TempDir()
	c := config{rounds: 2, jobs: 2, units: 2, work: root, baseline: filepath.Join(root, "old"), candidate: filepath.Join(root, "new"), out: filepath.Join(root, "results.jsonl"), requireZig: true}
	if err := os.WriteFile(c.baseline, []byte(launcher), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.candidate, []byte(strings.Replace(launcher, "ccache sccache", "ccache sccache [Zig shim]", 1)), 0700); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRecording(t *testing.T) {
	for _, tool := range []string{"make", "cargo"} {
		t.Run(tool, func(t *testing.T) {
			c := setup(t)
			c.only = tool
			if tool == "make" {
				for _, name := range []string{"make", "cc", "c++"} {
					if _, err := exec.LookPath(name); err != nil {
						t.Skip(err)
					}
				}
			} else {
				c.units = 1
			}
			var live, replay bytes.Buffer
			if err := run(c, &live); err != nil {
				t.Fatal(err)
			}
			if err := run(config{analyze: c.out}, &replay); err != nil || live.String() != replay.String() {
				t.Fatalf("saved replay differed: %v\n%s", err, replay.String())
			}
			file, err := os.Open(c.out)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			d := json.NewDecoder(file)
			for i := 0; i < c.rounds*3; i++ {
				var s sample
				if err := d.Decode(&s); err != nil {
					t.Fatal(err)
				}
				if s.Tool != tool || s.Mode != "recording" || s.Actions != c.units || s.Hits != 0 || s.Round != i/3 || s.Position != i%3 || s.Variant != names[order[i/3][i%3]] || s.Wall <= 0 {
					t.Fatalf("unexpected sample %+v", s)
				}
			}
			if d.Decode(&sample{}) != io.EOF {
				t.Fatal("extra samples")
			}
		})
	}
}

func TestIncompleteReplay(t *testing.T) {
	var buf bytes.Buffer
	for pos, v := range order[0] {
		s := sample{Mode: "installed", Tool: "make", Variant: names[v], Position: pos, Actions: 4, Jobs: 2, Hits: 4, Wall: 100}
		if err := json.NewEncoder(&buf).Encode(s); err != nil {
			t.Fatal(err)
		}
	}
	data := buf.String()
	if err := analyze(strings.NewReader(data), io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"",
		data + data,
		strings.Split(data, "\n")[0],
		strings.Replace(data, `"hits":4`, `"hits":3`, 1),
		strings.Replace(data, `"jobs":2`, `"jobs":3`, 1),
		strings.Replace(data, `"wall_us":100`, `"wall_us":0`, 1),
	} {
		if err := analyze(strings.NewReader(bad), io.Discard); err == nil {
			t.Errorf("accepted invalid data %s", bad)
		}
	}
}

func TestFallbackRejected(t *testing.T) {
	c := setup(t)
	c.only = "cargo"
	c.candidate = c.baseline
	if err := run(c, io.Discard); err == nil || !strings.Contains(err.Error(), "missing candidate Zig shim") {
		t.Fatalf("fallback error = %v", err)
	}
	if _, err := os.Stat(c.out); !os.IsNotExist(err) {
		t.Fatal("saved an incomplete run")
	}
	c.requireZig = false
	f, err := prepare(c, "cargo")
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	if _, err := f.run(0, true); err != nil {
		t.Fatal(err)
	}
	if err := f.write(f.outputs[0], "wrong", 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.verifyOutputs(); err == nil {
		t.Fatal("accepted mismatched argv")
	}
}
