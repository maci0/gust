// Routebench times one generated Zig build on several routes. Every round
// changes all sources, so no cache can answer, and rotates the route order.
//
// A route is none, remote or auto. A number limits compilers on the client:
// none-8 passes -j8 without workers, and auto-8 sets GUST_LOCAL_JOBS=8.
//
// With --warm=N it times N repeated builds that the client cache answers.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const buildZig = `const std = @import("std");
pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    for (0..%d) |i| {
        const exe = b.addExecutable(.{
            .name = b.fmt("part{d}", .{i}),
            .root_module = b.createModule(.{
                .root_source_file = b.path(b.fmt("src/part{d}.zig", .{i})),
                .target = target,
                .optimize = optimize,
            }),
        });
        b.installArtifact(exe);
    }
}
`

// Each program formats, parses and sorts, so the compiler analyzes a
// realistic share of the standard library.
const partZig = `const std = @import("std");
const Item = struct { name: []const u8, value: u64 };
fn less(_: void, a: Item, b: Item) bool {
    return a.value < b.value;
}
pub fn main() !void {
    var buf: [65536]u8 = undefined;
    var memory = std.heap.FixedBufferAllocator.init(&buf);
    const text = "[{\"name\":\"b\",\"value\":2},{\"name\":\"%s\",\"value\":1}]";
    const parsed = try std.json.parseFromSlice([]Item, memory.allocator(), text, .{});
    std.mem.sort(Item, parsed.value, {}, less);
    std.debug.print("{s} {d}\n", .{ parsed.value[0].name, parsed.value[0].value });
}
`

var routePattern = regexp.MustCompile(`^(none|remote|auto)(?:-([1-9][0-9]{0,3}))?$`)

type result struct {
	Route     string `json:"route"`
	Parts     int    `json:"parts"`
	Round     int    `json:"round"`
	WallMS    int64  `json:"wall_ms"`
	CPUMS     int64  `json:"client_cpu_ms"`
	Local     int    `json:"local"`
	Remote    int    `json:"remote"`
	Retries   int    `json:"retries"`
	Received  int64  `json:"received_bytes"`
	WarmUS    int64  `json:"warm_us,omitempty"`
	WarmCPUUS int64  `json:"warm_cpu_us,omitempty"`
}

func numbers(s string) ([]int, error) {
	var out []int
	for v := range strings.SplitSeq(s, ",") {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1024 {
			return nil, fmt.Errorf("invalid count %q", v)
		}
		out = append(out, n)
	}
	return out, nil
}

func generate(dir string, parts int, nonce string) error {
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "build.zig"), fmt.Appendf(nil, buildZig, parts), 0600); err != nil {
		return err
	}
	for i := range parts {
		text := fmt.Sprintf(partZig, fmt.Sprintf("%s-%d", nonce, i))
		if err := os.WriteFile(filepath.Join(dir, "src", fmt.Sprintf("part%d.zig", i)), []byte(text), 0600); err != nil {
			return err
		}
	}
	return nil
}

func command(ctx context.Context, gust, route, dir, cache string, extra []string) *exec.Cmd {
	m := routePattern.FindStringSubmatch(route)
	args := []string{"--trace=json"}
	env := append(os.Environ(), "GUST_CACHE_DIR="+cache, "GUST_LOCAL_JOBS="+m[2], "GUST_ROUTE="+m[1])
	build := []string{"zig", "build"}
	if m[1] == "none" {
		args = append(args, "--local")
		env = append(env, "GUST_ROUTE=", "GUST_LOCAL_JOBS=")
		if m[2] != "" {
			build = append(build, "-j"+m[2])
		}
	}
	cmd := exec.CommandContext(ctx, gust, slices.Concat(args, build, extra)...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// count reads the trace and rejects a build that skipped or repeated work.
func count(trace []byte, r *result) error {
	for lines := bufio.NewScanner(bytes.NewReader(trace)); lines.Scan(); {
		var e struct {
			Event    string
			Cached   bool
			Received int64 `json:"received_bytes"`
		}
		if !bytes.HasPrefix(lines.Bytes(), []byte("{")) || json.Unmarshal(lines.Bytes(), &e) != nil {
			continue
		}
		switch e.Event {
		case "local":
			r.Local++
		case "remote":
			r.Remote++
			r.Received += e.Received
			if e.Cached {
				return errors.New("a worker cache answered a changed source")
			}
		case "retry":
			r.Retries++
		case "hit", "pass":
			return fmt.Errorf("unexpected %s event", e.Event)
		}
	}
	if r.Local+r.Remote != r.Parts {
		return fmt.Errorf("%d local and %d remote actions, expected %d", r.Local, r.Remote, r.Parts)
	}
	return nil
}

func measure(ctx context.Context, gust, route string, parts, round, warm int, extra []string) (result, error) {
	r := result{Route: route, Parts: parts, Round: round}
	dir, err := os.MkdirTemp("", "routebench-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	project := filepath.Join(dir, "project")
	if err := generate(project, parts, fmt.Sprintf("%d-%s", time.Now().UnixNano(), route)); err != nil {
		return r, err
	}
	cmd := command(ctx, gust, route, project, filepath.Join(dir, "cache"), extra)
	var trace bytes.Buffer
	cmd.Stderr = &trace
	start := time.Now()
	err = cmd.Run()
	r.WallMS = time.Since(start).Milliseconds()
	if err != nil {
		return r, fmt.Errorf("%s: %w\n%s", route, err, trace.Bytes()[max(0, trace.Len()-2000):])
	}
	r.CPUMS = (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Milliseconds()
	if err := count(trace.Bytes(), &r); err != nil || warm == 0 {
		return r, err
	}
	// Outputs older than two seconds can be recognized by their metadata.
	// The first repetition reads them once more, so it is not timed.
	time.Sleep(2200 * time.Millisecond)
	var wall, cpu []int64
	for i := range warm + 1 {
		cmd := command(ctx, gust, route, project, filepath.Join(dir, "cache"), extra)
		trace.Reset()
		cmd.Stderr = &trace
		start := time.Now()
		if err := cmd.Run(); err != nil {
			return r, fmt.Errorf("warm %s: %w", route, err)
		}
		elapsed := time.Since(start).Microseconds()
		if hits := bytes.Count(trace.Bytes(), []byte("{\"event\":\"hit\"")); hits != parts {
			return r, fmt.Errorf("warm build had %d cache hits, expected %d", hits, parts)
		}
		if i > 0 {
			wall = append(wall, elapsed)
			cpu = append(cpu, (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Microseconds())
		}
	}
	r.WarmUS, r.WarmCPUUS = median(wall), median(cpu)
	return r, nil
}

func median(values []int64) int64 {
	slices.Sort(values)
	n := len(values)
	return (values[(n-1)/2] + values[n/2]) / 2
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("routebench", flag.ContinueOnError)
	gust := flags.String("gust", "bin/gust", "Gust executable")
	routes := flags.String("routes", "none,remote,auto", "comma-separated routes")
	partList := flags.String("parts", "1,4,16", "comma-separated numbers of programs")
	rounds := flags.Int("rounds", 3, "rounds per combination")
	warm := flags.Int("warm", 0, "repeated builds to time after each cold one")
	file := flags.String("out", "", "also write each run as a JSON line to this file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	parts, err := numbers(*partList)
	if err != nil {
		return err
	}
	names := strings.Split(*routes, ",")
	for _, name := range names {
		if !routePattern.MatchString(name) {
			return fmt.Errorf("invalid route %q", name)
		}
	}
	if *rounds < 1 || *warm < 0 {
		return errors.New("--rounds must be positive and --warm not negative")
	}
	exe, err := filepath.Abs(*gust)
	if err != nil {
		return err
	}
	log := io.Discard
	if *file != "" {
		f, err := os.Create(*file)
		if err != nil {
			return err
		}
		defer f.Close()
		log = f
	}
	fmt.Fprintf(out, "%-6s %-10s %9s %9s %9s %11s %6s %7s %8s\n", "PARTS", "ROUTE", "MEDIAN", "BEST", "WORST", "CLIENT CPU", "LOCAL", "REMOTE", "RETRIES")
	for _, n := range parts {
		all := map[string][]result{}
		for round := range *rounds {
			for i := range names {
				name := names[(i+round)%len(names)]
				r, err := measure(ctx, exe, name, n, round, *warm, flags.Args())
				if err != nil {
					return err
				}
				all[name] = append(all[name], r)
				line, _ := json.Marshal(r)
				if _, err := fmt.Fprintf(log, "%s\n", line); err != nil {
					return err
				}
			}
		}
		for _, name := range names {
			var wall, cpu, warmWall, warmCPU []int64
			var local, remote, retries int
			for _, r := range all[name] {
				wall, cpu = append(wall, r.WallMS), append(cpu, r.CPUMS)
				warmWall, warmCPU = append(warmWall, r.WarmUS), append(warmCPU, r.WarmCPUUS)
				local, remote, retries = local+r.Local, remote+r.Remote, retries+r.Retries
			}
			mid := median(wall)
			fmt.Fprintf(out, "%-6d %-10s %7dms %7dms %7dms %9dms %6d %7d %8d\n", n, name, mid, wall[0], wall[len(wall)-1], median(cpu), local, remote, retries)
			if *warm > 0 {
				fmt.Fprintf(out, "%-6d %-10s %7.2fms   client CPU %.2fms\n", n, "  warm", float64(median(warmWall))/1000, float64(median(warmCPU))/1000)
			}
		}
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "routebench:", err)
		os.Exit(1)
	}
}
