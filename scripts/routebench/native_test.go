package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

var nativeBaseline = flag.String("native-baseline", "", "released Gust to compare with the candidate")
var nativeCandidate = flag.String("native-candidate", "", "Gust with the new target probe")

// BenchmarkNativeObject includes the compiler's first use, giving each
// participant a new home, global cache, project and Gust store. Only the
// replay shares state. Rotate plain Zig and the two Gust executables.
func BenchmarkNativeObject(b *testing.B) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || *nativeBaseline == "" || *nativeCandidate == "" {
		b.Skip("requires Linux x86-64, -native-baseline and -native-candidate")
	}
	zig, err := exec.LookPath(os.Getenv("GUST_TEST_ZIG"))
	if err != nil || !filepath.IsAbs(zig) {
		b.Fatal("select Zig with GUST_TEST_ZIG")
	}
	names := []string{"plain", "baseline", "candidate"}
	paths := []string{zig, *nativeBaseline, *nativeCandidate}
	var expected []byte
	var key string
	results := map[string][]result{}
	for i := range b.N {
		for j := range paths {
			n := (i + j) % len(paths)
			root, err := os.MkdirTemp("", "gust-native-")
			if err != nil {
				b.Fatal(err)
			}
			func() {
				defer os.RemoveAll(root)
				if err := os.WriteFile(filepath.Join(root, "unit.zig"), []byte("export fn unit() usize {return 42;}\n"), 0600); err != nil {
					b.Fatal(err)
				}
				for phase := range 2 {
					label := names[n]
					if phase == 1 {
						label += "-replay"
					}
					r, object, action := measureObject(b, root, zig, paths[n], n == 0, phase)
					if expected == nil {
						expected = object
					}
					if !bytes.Equal(object, expected) {
						b.Fatalf("%s produced a different object", label)
					}
					if n != 0 {
						if key == "" {
							key = action
						}
						if action == "" || action != key {
							b.Fatalf("%s changed the action key", label)
						}
					}
					results[label] = append(results[label], r)
				}
			}()
		}
	}
	for label, runs := range results {
		var wall, cpu, memory, writes []int64
		for _, r := range runs {
			wall = append(wall, r.WallUS)
			cpu = append(cpu, r.CPUUS)
			memory = append(memory, r.MemoryKB)
			writes = append(writes, r.WriteKB)
		}
		b.ReportMetric(float64(median(wall))/1000, label+"-ms")
		b.ReportMetric(float64(median(cpu))/1000, label+"-cpu-ms")
		b.ReportMetric(float64(median(memory)), label+"-rss-KiB")
		b.ReportMetric(float64(median(writes)), label+"-written-KiB")
	}
}

func measureObject(b *testing.B, root, zig, binary string, plain bool, hits int) (result, []byte, string) {
	b.Helper()
	if !filepath.IsAbs(binary) {
		b.Fatal("provide absolute executable paths")
	}
	ctx, cancel := context.WithTimeout(b.Context(), 2*time.Minute)
	defer cancel()
	args := []string{"build-obj", "unit.zig", "-fstrip", "-OReleaseSmall", "-femit-bin=unit.o"}
	if !plain {
		args = append([]string{"--local", "--trace=json", "zig"}, args...)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "LC_ALL=C", "GUST_WORKERS=off", "GUST_ZIG=" + zig,
		"GUST_CACHE_DIR=" + filepath.Join(root, "gust"), "ZIG_GLOBAL_CACHE_DIR=" + filepath.Join(root, "global")}
	start := time.Now()
	trace, err := cmd.CombinedOutput()
	r := result{Parts: 1, WallUS: time.Since(start).Microseconds()}
	if err != nil {
		b.Fatalf("build-obj: %v: %s", err, trace)
	}
	r.CPUUS = (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Microseconds()
	use := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	r.MemoryKB, r.WriteKB = int64(use.Maxrss), int64(use.Oublock)/2
	var action struct{ Key string }
	if !plain {
		if err := count(trace, &r, hits); err != nil || r.Remote+r.Retries != 0 {
			b.Fatalf("unexpected route: %v: %s", err, trace)
		}
		first, _, _ := strings.Cut(string(trace), "\n")
		if err := json.Unmarshal([]byte(first), &action); err != nil {
			b.Fatal(err)
		}
	}
	path := filepath.Join(root, "unit.o")
	object, err := os.ReadFile(path)
	if err != nil || len(object) == 0 {
		b.Fatal("missing object", err)
	}
	if err := os.Remove(path); err != nil {
		b.Fatal(err)
	}
	return r, object, action.Key
}
