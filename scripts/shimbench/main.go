// Command shimbench compares actual compiler shims with identical controllers,
// inputs, protocol frames, output checks and compiler caches.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"gust/internal/shim"
)

type contender struct{ name, exe, shim string }
type test struct {
	name string
	run  func(contender) error
}

var tmp string

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func pct(samples []float64, n int) float64 {
	samples = slices.Clone(samples)
	slices.Sort(samples)
	return samples[(len(samples)*n+99)/100-1]
}
func measure(t test, clients []contender, n int) {
	samples := make([][]float64, len(clients))
	for _, c := range clients {
		must(t.run(c))
	}
	for i := 0; i < n; i++ {
		for j := range clients {
			k := (i + j) % len(clients)
			start := time.Now()
			must(t.run(clients[k]))
			samples[k] = append(samples[k], float64(time.Since(start).Microseconds())/1000)
		}
	}
	for i, c := range clients {
		fmt.Printf("%-18s  %-10s  %5d  %10.3f  %10.3f\n", t.name, c.name, n, pct(samples[i], 50), pct(samples[i], 95))
	}
	if len(clients) >= 2 {
		var savings []float64
		for i := range n {
			savings = append(savings, samples[0][i]-samples[1][i])
		}
		fmt.Printf("Median difference between Go and Zig  %.3f ms\n", pct(savings, 50))
	}
}

func relay() (test, func()) {
	path := filepath.Join(tmp, "relay")
	listener, err := net.Listen("unix", path)
	must(err)
	reply := bytes.Repeat([]byte("GUST"), 4608)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			if dir, args, err := shim.ReadRequest(conn); err == nil && len(args) == 5 && dir != "" {
				must(shim.Reply(conn, reply))
			}
			conn.Close()
		}
	}()
	return test{"shim round trip", func(c contender) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, c.shim, "build-obj", "-Mroot=unit.zig", "--name", "unit", "--listen=-")
		cmd.Env = append(os.Environ(), "GUST_INTERNAL_SOCKET="+path, "GUST_INTERNAL_ZIG=/nonexistent")
		cmd.Stdin = bytes.NewReader(append([]byte{1}, make([]byte, 15)...))
		cmd.Stderr = os.Stderr
		got, err := cmd.Output()
		if err != nil {
			return err
		}
		if !bytes.Equal(got, reply) {
			return fmt.Errorf("incorrect relay %s", c.name)
		}
		return nil
	}}, func() { listener.Close() }
}

func graph(compiler string, fixture string, count, jobs int, remove bool) test {
	dir := filepath.Join(tmp, fixture)
	must(os.MkdirAll(dir, 0700))
	args := []string{"build", fmt.Sprintf("-j%d", jobs), "--seed=0x3a"}
	if fixture == "objects" {
		for _, file := range []string{"build.zig", "unit.zig"} {
			b, err := os.ReadFile("scripts/shimbench/" + file)
			must(err)
			must(os.WriteFile(filepath.Join(dir, file), b, 0600))
		}
		args = append(args, fmt.Sprintf("-Dcount=%d", count))
	} else {
		if _, err := os.Stat(filepath.Join(dir, "build.zig")); os.IsNotExist(err) {
			data, err := os.ReadFile("examples/zig/build.zig")
			must(err)
			must(os.WriteFile(filepath.Join(dir, "build.zig"), data, 0600))
			must(os.CopyFS(filepath.Join(dir, "src"), os.DirFS("examples/zig/src")))
		}
		args = append(args, "-Doptimize=small")
	}
	want := []string{}
	cold := true
	return test{fmt.Sprintf("%s %d -j%d", fixture, count, jobs), func(c contender) error {
		if remove {
			must(os.RemoveAll(filepath.Join(dir, ".zig-cache", "o")))
			must(os.RemoveAll(filepath.Join(dir, "zig-out")))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		argv := args
		if c.name != "plain Zig" {
			argv = append([]string{"--local", "--trace=json", "zig"}, args...)
		}
		cmd := exec.CommandContext(ctx, c.exe, argv...)
		cmd.Dir = dir
		shim := c.shim
		if c.name == "Go" {
			shim = "go"
		}
		cmd.Env = append(os.Environ(), "GUST_CACHE_DIR="+filepath.Join(tmp, "cache"), "GUST_ZIG_SHIM="+shim, "GUST_ZIG="+compiler, "GUST_WORKERS=off")
		got, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("build %s: %w: %s", c.name, err, got)
		}
		if c.name != "plain Zig" {
			var keys []string
			scan := bufio.NewScanner(bytes.NewReader(got))
			for scan.Scan() {
				var e struct{ Event, Key string }
				if json.Unmarshal(scan.Bytes(), &e) != nil {
					continue
				}
				if e.Event == "pass" || e.Event == "retry" {
					return fmt.Errorf("unexpected fallback: %s", scan.Text())
				}
				if e.Event == "hit" || (e.Event == "local" && cold) {
					keys = append(keys, e.Key)
				}
			}
			if len(keys) != count {
				return fmt.Errorf("expected %d hits for %s: %s", count, c.name, got)
			}
			slices.Sort(keys)
			if cold {
				want = keys
				cold = false
			} else if !slices.Equal(want, keys) {
				return fmt.Errorf("different action keys")
			}
		}
		return nil
	}}
}

func main() {
	live := flag.Bool("fleet", false, "measure on enrolled Linux x86-64 workers")
	n := flag.Int("samples", 24, "samples per graph and implementation")
	r := flag.Int("starts", 300, "one-shot relay sample count")
	k := flag.Int("objects", 64, "independent objects in the large graph")
	exe := flag.String("gust", "bin/gust", "Go coordinator and shim")
	shim := flag.String("shim", "bin/zig-shim", "Zig shim")
	flag.Parse()
	if *n < 1 || *r < 1 || *k < 1 {
		panic("counts must be positive")
	}
	if *live {
		must(onFleet(*n, *r, *k))
		return
	}
	var err error
	tmp, err = os.MkdirTemp("", "gust-shim-")
	must(err)
	defer os.RemoveAll(tmp)
	g, err := filepath.Abs(*exe)
	must(err)
	z, err := filepath.Abs(*shim)
	must(err)
	compiler, err := exec.LookPath("zig")
	must(err)
	compiler, err = filepath.Abs(compiler)
	must(err)
	goShim := filepath.Join(tmp, "zig")
	must(os.Symlink(g, goShim))
	clients := []contender{{"Go", g, goShim}, {"Zig", g, z}}
	for _, c := range clients {
		f, err := os.Open(c.shim)
		must(err)
		h := sha256.New()
		size, err := io.Copy(h, f)
		must(err)
		f.Close()
		fmt.Printf("%s  %d bytes  %x\n", c.name, size, h.Sum(nil))
	}
	fmt.Printf("%-18s  %-10s  %5s  %10s  %10s\n", "WORKLOAD", "SHIM", "RUNS", "MEDIAN ms", "P95 ms")
	rt, done := relay()
	measure(rt, clients, *r)
	done()
	clients = append(clients, contender{"plain Zig", compiler, ""})
	for _, j := range []int{4, 1, 16} {
		if j == 4 {
			measure(graph(compiler, "executables", 4, j, false), clients, *n)
		}
		measure(graph(compiler, "objects", *k, j, false), clients, *n)
	}
}
