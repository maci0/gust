package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gust/internal/store"
	"gust/scripts/internal/zigcheck"
)

var (
	discoveryGust     = flag.String("discovery-gust", "", "prebuilt Gust for result discovery checks")
	discoveryBaseline = flag.Bool("discovery-baseline", false, "measure the pre-discovery scheduler")
	discoveryExec     = flag.Bool("discovery-exec", false, "count actual worker object compilers with strace")
	discoveryCSV      = flag.String("discovery-csv", "", "append sanitized phase measurements to this CSV file")
)

// Install the two object files separately so each can be compared with plain Zig.
const objectGraph = `const std = @import("std");
pub fn build(b: *std.Build) void {
    const optimize = b.standardOptimizeOption(.{});
    const single = b.option(bool, "single", "only add") orelse false;
    const reverse = b.option(bool, "reverse", "reverse graph") orelse false;
    const names: [2][]const u8 = if (reverse) .{"mul", "add"} else .{"add", "mul"};
    for (names) |name| {
        if (single and std.mem.eql(u8, name, "mul")) continue;
        const obj = b.addObject(.{
            .name = name,
            .root_module = b.createModule(.{
                .root_source_file = b.path(b.fmt("{s}.zig", .{name})),
                .target = b.graph.host, .optimize = optimize, .strip = true,
            }),
        });
        b.getInstallStep().dependOn(&b.addInstallFile(obj.getEmittedBin(), b.fmt("{s}.o", .{name})).step);
    }
}
`

// Include the outer binary bootstrap and handshakes. Each session owns
// its files and the parent test removes the whole private fixture.
const meter = `#!/bin/bash
set -euo pipefail
dir=$(mktemp -d "$FLEET_ROOT/streams/session-XXXXXXXX")
runner=()
if test -n "${COUNT_COMPILERS:-}"; then
    runner=(strace -f -s 1024 -e trace=execve -o "$dir/exec")
fi
tee "$dir/request" | "${runner[@]}" "$FLEET_ROOT/bin/sortie" "$@" | tee "$dir/reply"
`

type discoveryFixture struct {
	suite
	first    map[string]event
	original map[string][]byte
}

func TestDiscoverZigResults(t *testing.T) {
	if os.Getenv("GUST_TEST_ZIG") == "" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("set GUST_TEST_ZIG on Linux x86-64")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	compiler, err := executable(os.Getenv("GUST_TEST_ZIG"))
	if err != nil {
		t.Fatal(err)
	}
	gust := *discoveryGust
	if gust == "" {
		if *discoveryBaseline {
			t.Fatal("set -discovery-gust to a pre-discovery executable")
		}
		gust = filepath.Join(t.TempDir(), "gust")
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", gust, "../../cmd/gust")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v: %s", err, out)
		}
	}
	gust, err = executable(gust)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := zigcheck.Setup(root, compiler); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "meter"), []byte(meter), 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := configuration(false, "gust-b")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sortie, cfg.WorkerSlots = "meter", 1
	f := discoveryFixture{suite: suite{root: root, gust: gust, zig: compiler, cfg: cfg, opt: "ReleaseSmall"}}
	if version, err := exec.CommandContext(ctx, compiler, "version").Output(); err == nil && bytes.HasPrefix(version, []byte("0.17.")) {
		f.opt = "small"
	}
	f.run(t, ctx, "cold", "cold")
	f.run(t, ctx, "warm", "cold")
	f.cfg.Workers = []string{"gust-a", "gust-b"}
	f.run(t, ctx, "only-b", "fresh")
	// The old scheduler may have populated A during that comparison.
	a := filepath.Join(root, "homes", "gust-a")
	if err := os.Rename(a, a+"-previous"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	f.cfg.Workers = []string{"gust-a"}
	f.run(t, ctx, "seed-a", "seed")
	if err := os.CopyFS(a+"-seed", os.DirFS(a)); err != nil {
		t.Fatal(err)
	}
	f.cfg.Workers = []string{"gust-b", "gust-a"}
	f.run(t, ctx, "overlap", "overlap")
	// Restore the same starting copies before reversing both lists.
	if err := os.Rename(a, a+"-overlap"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a+"-seed", a); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(f.cfg.Workers)
	f.run(t, ctx, "reverse", "reverse")
	f.run(t, ctx, "edit", "reverse")
	if *discoveryBaseline {
		return
	}
	w := store.Store{Dir: filepath.Join(a, ".cache/gust/worker")}
	blob := w.Blob(store.Sum(f.original["add"]))
	if err := os.WriteFile(blob, make([]byte, len(f.original["add"])), 0600); err != nil {
		t.Fatal(err)
	}
	f.run(t, ctx, "damage", "damage")
	f.run(t, ctx, "forgot", "forgot")
}

func (f *discoveryFixture) run(t *testing.T, ctx context.Context, phase, cache string) {
	t.Helper()
	f.project = filepath.Join(f.root, "project-"+phase)
	if err := os.Mkdir(f.project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.project, "build.zig"), []byte(objectGraph), 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"add", "mul"}
	args := []string{"build", "-j2", "-Doptimize=" + f.opt}
	if phase == "seed-a" || phase == "damage" || phase == "forgot" {
		args = append(args, "-Dsingle=true")
		names = names[:1]
	}
	if phase == "reverse" {
		args = append(args, "-Dreverse=true")
	}
	for _, name := range names {
		path := name + ".zig"
		data, err := os.ReadFile(filepath.Join("../../examples/zig-objects", path))
		if err != nil {
			t.Fatal(err)
		}
		if phase == "edit" && name == "add" {
			data = bytes.ReplaceAll(data, []byte("a + b"), []byte("a - b"))
		}
		if err := os.WriteFile(filepath.Join(f.project, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	env, err := f.environment(cache, false)
	if err != nil {
		t.Fatal(err)
	}
	if *discoveryExec {
		env = append(env, "COUNT_COMPILERS=1")
	}
	if out, err := f.command(ctx, env, f.zig, args...).CombinedOutput(); err != nil {
		t.Fatalf("plain %s: %v: %s", phase, err, out)
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(f.project, "zig-out", name+".o"))
		if err != nil || len(data) == 0 {
			t.Fatalf("%s %s: %v", phase, name, err)
		}
		return data
	}
	want := map[string][]byte{}
	for _, name := range names {
		want[name] = read(name)
	}
	if err := f.clean(); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(f.root, "contacts")
	if err := os.WriteFile(log, nil, 0600); err != nil {
		t.Fatal(err)
	}
	streams := filepath.Join(f.root, "streams")
	if err := os.Mkdir(streams, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := f.command(ctx, env, f.gust, append([]string{"--trace=json", "zig"}, args...)...)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("%s: %v: %s", phase, err, out)
	}
	tr, err := parse(out)
	if err != nil || len(tr.Actions) != len(names) || len(tr.Retries) != 0 || tr.Summary.Pass != 0 {
		t.Fatalf("%s trace: %v: %s", phase, err, out)
	}
	for _, name := range names {
		if !bytes.Equal(read(name), want[name]) {
			t.Fatalf("%s: %s differs from plain Zig", phase, name)
		}
	}
	if phase == "cold" {
		f.first, f.original = tr.Actions, want
	}
	contacts, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, phase, names, tr, strings.Fields(string(contacts)), want)
	measureDiscovery(t, phase, streams, tr, cmd, elapsed)
}

func measureDiscovery(t *testing.T, phase, streams string, tr trace, cmd *exec.Cmd, elapsed time.Duration) {
	t.Helper()
	var sent, received, upload, outputs int64
	misses := 0
	for _, a := range tr.Actions {
		sent += a.WireSent
		received += a.WireReceived
		upload += a.Sent
		outputs += a.Received
		if !a.Cached {
			misses++
		}
	}
	var pipes [2]int64
	sessions, err := os.ReadDir(streams)
	if err != nil {
		t.Fatal(err)
	}
	starts := 0
	for _, session := range sessions {
		if *discoveryExec {
			data, err := os.ReadFile(filepath.Join(streams, session.Name(), "exec"))
			if err != nil {
				t.Fatal(err)
			}
			starts += bytes.Count(data, []byte(`", "build-obj",`))
		}
		for i, file := range []string{"request", "reply"} {
			st, err := os.Stat(filepath.Join(streams, session.Name(), file))
			if err != nil {
				t.Fatal(err)
			}
			pipes[i] += st.Size()
		}
	}
	if *discoveryExec {
		t.Logf("%s worker object compiler starts=%d", phase, starts)
		if starts != misses {
			t.Fatalf("%s: saw %d object compilers for %d misses", phase, starts, misses)
		}
	}
	if err := os.RemoveAll(streams); err != nil {
		t.Fatal(err)
	}
	u := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	cpu := (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Milliseconds()
	t.Logf("%s elapsed=%d cpu=%d rss=%d io=%d/%d files=%d/%d action=%d/%d pipes=%d/%d sessions=%d", phase, elapsed.Milliseconds(), cpu, u.Maxrss, u.Inblock*512, u.Oublock*512, upload, outputs, sent, received, pipes[0], pipes[1], len(sessions))
	if *discoveryCSV == "" {
		return
	}
	file, err := os.OpenFile(*discoveryCSV, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() == 0 {
		if _, err := fmt.Fprintln(file, "route,phase,add,mul,client_hits,worker_hits,misses,compiler_starts,elapsed_ms,cpu_ms,rss_kib,read_bytes,write_bytes,input_bytes,output_bytes,action_sent,action_received,pipe_sent,pipe_received,sessions,directory_requests,keys,fetches,stale,discovered"); err != nil {
			t.Fatal(err)
		}
	}
	route, count := "candidate", ""
	if *discoveryBaseline {
		route = "baseline"
	}
	if *discoveryExec {
		count = fmt.Sprint(starts)
	}
	sum := tr.Summary
	_, err = fmt.Fprintf(file, "%s,%s,%s,%s,%d,%d,%d,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n",
		route, phase, tr.Actions["add"].Worker, tr.Actions["mul"].Worker, sum.Hits, sum.Remote-misses, misses, count,
		elapsed.Milliseconds(), cpu, u.Maxrss, u.Inblock*512, u.Oublock*512, upload, outputs, sent, received, pipes[0], pipes[1], len(sessions),
		sum.Directory, sum.Lookups, sum.Fetches, sum.Misses, sum.Found)
	if err != nil {
		t.Fatal(err)
	}
}

func (f *discoveryFixture) check(t *testing.T, phase string, names []string, tr trace, contacts []string, want map[string][]byte) {
	t.Helper()
	sum := tr.Summary
	overlap := phase == "overlap" || phase == "reverse"
	// The fixture has two valid published objects and no failed attempts.
	// After two publications, the remaining requests are lookup batches.
	batches := sum.Directory - sum.Found
	if !*discoveryBaseline && overlap && (batches < 1 || batches > 2) {
		t.Fatalf("%s: expected one or two lookup batches, got %+v", phase, sum)
	}
	var found int64
	for _, name := range names {
		a := tr.Actions[name]
		edited := phase == "edit" && name == "add"
		if a.Command != "build-obj" || (a.Key == f.first[name].Key) == edited || bytes.Equal(want[name], f.original[name]) == edited {
			t.Fatalf("%s %s: invalid action identity or contents: %+v", phase, name, a)
		}
		t.Logf("%s %s %s worker=%s cached=%v", phase, name, a.Event, a.Worker, a.Cached)
		if phase == "warm" || phase == "edit" && !edited {
			if a.Event != "hit" || !a.Cached || phase == "warm" && len(contacts) != 0 {
				t.Fatalf("expected offline hit: %s %s: %+v, contacts %v", phase, name, a, contacts)
			}
			continue
		}
		if a.Event != "remote" || !slices.Contains(f.cfg.Workers, a.Worker) || !slices.Contains(contacts, a.Worker) || a.Received <= 0 {
			t.Fatalf("unexpected route: %s %s: %+v (%v)", phase, name, a, contacts)
		}
		if phase == "cold" || phase == "seed-a" || edited {
			if a.Cached {
				t.Fatal("expected new compile", phase, name)
			}
			continue
		}
		if *discoveryBaseline {
			continue
		}
		worker := "gust-b"
		if overlap && name == "add" {
			worker = "gust-a"
			// B can serve an earlier, independent addition when it is
			// first in enrollment. A shared batch must always split.
			if batches == 2 && f.cfg.Workers[0] == "gust-b" && a.Worker == "gust-b" {
				worker = "gust-b"
			}
		}
		if !a.Cached || !a.Discovered || a.Sent != 0 || a.Worker != worker {
			t.Fatalf("%s %s expected verified copy on %s: %+v", phase, name, worker, a)
		}
		found++
		if (phase == "only-b" || phase == "forgot") && !slices.Equal(contacts, []string{"gust-b"}) {
			t.Fatal("contacted a nonholder", contacts)
		}
	}
	t.Logf("%s directory=%d lookups=%d fetches=%d stale=%d accepted=%d", phase, sum.Directory, sum.Lookups, sum.Fetches, sum.Misses, sum.Found)
	var wantStale int64
	if phase == "damage" {
		wantStale = 1
	}
	if !*discoveryBaseline && (sum.Found != found || sum.Lookups != int64(sum.Remote) || sum.Fetches != found+sum.Misses ||
		sum.Misses != wantStale || (phase == "warm") != (sum.Directory == 0)) {
		t.Fatalf("%s: invalid discovery summary %+v", phase, sum)
	}
}
