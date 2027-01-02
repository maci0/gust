// Command cpusample measures numbered Zig compilers from an isolated pilot.
// Only aggregate counters and program numbers leave the machine.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type identity struct {
	pid   int
	start uint64
}
type task struct {
	part  int
	ticks uint64
}
type reading struct {
	Ticks, Peak, Full, Scans, ElapsedMS int
	Seen                                []int
}

func program(args []string, size int) (int, bool) {
	if len(args) < 5 || args[1] != "build-exe" || !slices.Contains(args, "--listen=-") ||
		!slices.Contains(args, "--build-root") {
		return 0, false
	}
	i := slices.Index(args, "--name")
	if i < 0 || i+1 >= len(args) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(args[i+1], "part"))
	return n, err == nil && n >= 0 && n < size && args[i+1] == "part"+strconv.Itoa(n)
}

func counters(data []byte) (uint64, uint64, bool) {
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return 0, 0, false
	}
	f := strings.Fields(string(data[i+1:]))
	if len(f) < 20 {
		return 0, 0, false
	}
	u, a := strconv.ParseUint(f[11], 10, 64)
	s, b := strconv.ParseUint(f[12], 10, 64)
	start, c := strconv.ParseUint(f[19], 10, 64)
	return start, u + s, a == nil && b == nil && c == nil
}

type observer struct {
	size, cpus int
	seen       map[int]bool
}

func (o *observer) scan() map[identity]task {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		panic(err)
	}
	out := make(map[identity]task)
	for _, d := range entries {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		base := "/proc/" + d.Name()
		exe, err := os.Readlink(base + "/exe")
		if err != nil || filepath.Base(exe) != "zig" {
			continue
		}
		raw, err := os.ReadFile(base + "/cmdline")
		if err != nil {
			continue
		}
		n, ok := program(strings.Split(string(raw), "\x00"), o.size)
		if !ok {
			continue
		}
		raw, err = os.ReadFile(base + "/stat")
		if err != nil {
			continue
		}
		start, cpu, ok := counters(raw)
		if ok {
			out[identity{pid, start}] = task{n, cpu}
		}
	}
	return out
}

func (o *observer) window(ms int) reading {
	var r reading
	start := time.Now()
	var prev map[identity]task
	for {
		cur := o.scan()
		r.Scans++
		r.Peak = max(r.Peak, len(cur))
		if len(cur) >= o.cpus {
			r.Full++
		}
		for id, v := range cur {
			if !o.seen[v.part] {
				r.Seen = append(r.Seen, v.part)
				o.seen[v.part] = true
			}
			if p, ok := prev[id]; ok && p.part == v.part && v.ticks >= p.ticks {
				r.Ticks += int(v.ticks - p.ticks)
			}
		}
		prev = cur
		if remaining := time.Duration(ms)*time.Millisecond - time.Since(start); remaining > 0 {
			time.Sleep(min(20*time.Millisecond, remaining))
		} else {
			break
		}
	}
	slices.Sort(r.Seen)
	r.ElapsedMS = int(time.Since(start).Milliseconds())
	return r
}

func main() {
	if len(os.Args) != 3 {
		panic("expected program count and CPU count")
	}
	size, err := strconv.Atoi(os.Args[1])
	cpus, err2 := strconv.Atoi(os.Args[2])
	if err != nil || err2 != nil || size <= 0 || cpus <= 0 {
		panic("invalid sample parameters")
	}
	o := observer{size, cpus, map[int]bool{}}
	stat, err := os.ReadFile("/proc/self/stat")
	if _, _, ok := counters(stat); err != nil || !ok {
		panic("process accounting unavailable")
	}
	fmt.Println("ready")
	input := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for input.Scan() {
		if input.Text() == "stop" {
			return
		}
		ms, err := strconv.Atoi(input.Text())
		if err != nil || ms < 0 || ms > 1000 {
			panic("invalid window")
		}
		if err := enc.Encode(o.window(ms)); err != nil {
			panic(err)
		}
	}
}
