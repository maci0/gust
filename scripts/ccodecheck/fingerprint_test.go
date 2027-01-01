package main

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"gust/scripts/internal/zigcheck"
)

var before = flag.String("fingerprint-baseline", "", "absolute path to the released Gust")
var after = flag.String("fingerprint-candidate", "", "absolute path to the candidate Gust")

// Use the same project path and populated Zig global cache for all routes.
// An explicit target forces both the pure and complete library identities.
func BenchmarkCObjectFingerprints(b *testing.B) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || *before == "" || *after == "" {
		b.Skip("requires Linux x86-64 and both fingerprint executables")
	}
	zig, err := exec.LookPath(os.Getenv("GUST_TEST_ZIG"))
	if err != nil || !filepath.IsAbs(*before) || !filepath.IsAbs(*after) {
		b.Fatal("select GUST_TEST_ZIG and absolute Gust executable paths")
	}
	c := check{root: b.TempDir(), zig: zig}
	files := filepath.Join(c.root, "project")
	obj := filepath.Join(files, "unit.o")
	cache := filepath.Join(c.root, "cache")
	type sample struct {
		wall, cpu, rss, reads, writes int64
	}
	phases := []string{"cold", "warm", "clean", "edit"}
	routes := []string{"plain", "baseline", "candidate"}
	paths := []string{zig, *before, *after}
	var runs [4][3][]sample
	for round := 0; b.Loop(); round++ {
		var digests [2][32]byte
		var keys [2]string
		for index := range routes {
			i := (round + index) % len(routes)
			if err := errors.Join(os.RemoveAll(files), os.RemoveAll(cache)); err != nil {
				b.Fatal(err)
			}
			version := 0
			for p, phase := range phases {
				switch phase {
				case "clean":
					if err := errors.Join(c.clean(), os.Remove(obj)); err != nil {
						b.Fatal(err)
					}
				case "edit":
					version++
				}
				hit := phase == "warm" || phase == "clean"
				if !hit {
					body := fmt.Sprintf("int answer(void) { return %d; }\n", 2*round+version+42)
					if err := c.write("unit.c", body); err != nil {
						b.Fatal(err)
					}
				}
				args := []string{"build-obj", "unit.c", "-target", "x86_64-linux-musl", "-fstrip", "-OReleaseSmall", "-femit-bin=unit.o"}
				if i != 0 {
					args = append([]string{"--local", "--trace=json", "zig"}, args...)
				}
				cmd := c.command(paths[i], args...)
				start := time.Now()
				trace, err := cmd.CombinedOutput()
				wall := time.Since(start).Microseconds()
				if err != nil {
					b.Fatalf("%s %s: %v: %s", routes[i], phase, err, trace)
				}
				ps := cmd.ProcessState
				u := ps.SysUsage().(*syscall.Rusage)
				cpu := (ps.UserTime() + ps.SystemTime()).Microseconds()
				runs[p][i] = append(runs[p][i], sample{wall, cpu, int64(u.Maxrss), int64(u.Inblock) / 2, int64(u.Oublock) / 2})
				if i != 0 {
					events, err := zigcheck.Parse(trace)
					action := events.Actions["unit"]
					want := "local"
					if hit {
						want = "hit"
					}
					if err != nil || len(events.Actions) != 1 || len(events.Retries)+len(events.Passes) != 0 ||
						action.Event != want || action.Command != "build-obj" || action.Cached != hit || action.Reason != "" {
						b.Fatalf("%s %s: unexpected trace %s: %v", routes[i], phase, trace, err)
					}
					if keys[version] != "" && keys[version] != action.Key {
						b.Fatal("different action keys")
					}
					keys[version] = action.Key
					if memos, err := os.ReadDir(filepath.Join(cache, "support", "fingerprints")); err != nil || len(memos) != 2 {
						b.Fatal("expected both fingerprint memos", err)
					}
				}
				data, err := os.ReadFile(obj)
				sum := sha256.Sum256(data)
				if err != nil || len(data) == 0 || digests[version] != [32]byte{} && digests[version] != sum {
					b.Fatalf("%s %s: missing or different object: %v", routes[i], phase, err)
				}
				digests[version] = sum
			}
		}
		if digests[0] == digests[1] || keys[0] == keys[1] {
			b.Fatal("edit did not change the key and object")
		}
	}
	b.Log("Phase    Route       Wall us   P95 us   CPU us   RSS KiB   Read KiB   Write KiB")
	for p, phase := range phases {
		for i, route := range routes {
			var columns [5][]int64
			for _, r := range runs[p][i] {
				for k, v := range []int64{r.wall, r.cpu, r.rss, r.reads, r.writes} {
					columns[k] = append(columns[k], v)
				}
			}
			var median [5]int64
			for k, v := range columns {
				slices.Sort(v)
				median[k] = (v[(len(v)-1)/2] + v[len(v)/2]) / 2
			}
			b.Logf("%-8s %-10s %8d %8d %8d %9d %10d %11d", phase, route, median[0], columns[0][(95*b.N-1)/100], median[1], median[2], median[3], median[4])
		}
	}
}
