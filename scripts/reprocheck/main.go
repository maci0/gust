// Command reprocheck verifies Gust against reproducible-builds.org conventions:
// SOURCE_DATE_EPOCH, BUILD_PATH_PREFIX_MAP, varied build paths, timezones,
// locales, umask, client/worker cache hits, and optional self-reproducibility.
// Correctness checks compare bytes (SHA-256) and never use timing thresholds.
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/reprocheck [options]

OPTIONS
  --gust PATH        Gust executable to check (default bin/gust)
  --zig PATH         Zig compiler to check (default $GUST_ZIG or zig)
  --self             Also rebuild Gust from two distinct clones and compare
  --all-targets      With --self, verify all four release targets
  --no-traditional   Skip C, C++ and Rust checks
  --timeout TIME     Bound the entire run (default 10m)

EXAMPLES
  scripts/headless.sh go run ./scripts/reprocheck
  scripts/headless.sh go run ./scripts/reprocheck --self
  scripts/headless.sh go run ./scripts/reprocheck --self --all-targets
`

type config struct {
	gust, zig      string
	self           bool
	allTargets     bool
	noTraditional  bool
	out            io.Writer
	root           string
	diffoscopePath string
}

type variation struct {
	name   string
	dir    string
	tz     string
	locale string
	umask  int
	epoch  string
	hasSDE bool
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (c *config) assertEqual(label, pathA, pathB string) error {
	a, err := os.ReadFile(pathA)
	if err != nil {
		return fmt.Errorf("%s: read %s: %w", label, pathA, err)
	}
	b, err := os.ReadFile(pathB)
	if err != nil {
		return fmt.Errorf("%s: read %s: %w", label, pathB, err)
	}
	if bytes.Equal(a, b) {
		return nil
	}
	sumA := sha256.Sum256(a)
	sumB := sha256.Sum256(b)
	msg := fmt.Sprintf("%s: outputs differ (%s len=%d vs %s len=%d)",
		label, hex.EncodeToString(sumA[:6]), len(a), hex.EncodeToString(sumB[:6]), len(b))
	if c.diffoscopePath != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, c.diffoscopePath, "--text", "-", pathA, pathB).Output()
		if len(out) > 0 {
			lines := strings.Split(string(out), "\n")
			if len(lines) > 40 {
				lines = append(lines[:40], "... (truncated)")
			}
			msg += "\n" + strings.Join(lines, "\n")
		}
	}
	return errors.New(msg)
}

func runIn(ctx context.Context, dir string, env []string, umask int, name string, args ...string) ([]byte, []byte, error) {
	old := syscall.Umask(umask)
	defer syscall.Umask(old)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func baseEnv(home, cache, zigGlobal, tz, locale string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"TMPDIR=" + os.TempDir(),
		"GUST_CACHE_DIR=" + cache,
		"GUST_WORKERS=off",
		"ZIG_GLOBAL_CACHE_DIR=" + zigGlobal,
		"TZ=" + tz,
		"LC_ALL=" + locale,
		"LANG=" + locale,
		"NO_COLOR=1",
	}
	// A rustc from rustup looks for its toolchain below the real home.
	if rh := cmp.Or(os.Getenv("RUSTUP_HOME"), filepath.Join(os.Getenv("HOME"), ".rustup")); filepath.IsAbs(rh) {
		env = append(env, "RUSTUP_HOME="+rh)
	}
	return env
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0644)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
}

type jsonEvent struct {
	Event  string `json:"event"`
	Key    string `json:"key"`
	Hits   int64  `json:"hits"`
	Local  int64  `json:"local"`
	Remote int64  `json:"remote"`
	Pass   int64  `json:"pass"`
}

func parseEvents(stderr []byte) ([]jsonEvent, error) {
	var events []jsonEvent
	for _, line := range strings.Split(strings.TrimSpace(string(stderr)), "\n") {
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var e jsonEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("invalid trace JSON %q: %w", line, err)
		}
		events = append(events, e)
	}
	return events, nil
}

func actionKey(events []jsonEvent, wantKind string) (string, error) {
	for _, e := range events {
		if e.Event == wantKind && e.Key != "" {
			return e.Key, nil
		}
	}
	return "", fmt.Errorf("expected %s action event, got %+v", wantKind, events)
}

func (c *config) checkZig(ctx context.Context) error {
	varA := variation{name: "a", dir: filepath.Join(c.root, "zig-a"), tz: "UTC", locale: "C", umask: 0o022, epoch: "1700000000", hasSDE: true}
	varB := variation{name: "b", dir: filepath.Join(c.root, "zig-much-longer-build-path-b"), tz: "Pacific/Auckland", locale: "C.UTF-8", umask: 0o077, epoch: "1700000000", hasSDE: true}

	const source = `pub export fn add(a: i32, b: i32) i32 {
    return a + b;
}
`
	for _, v := range []variation{varA, varB} {
		if err := writeFile(filepath.Join(v.dir, "mod.zig"), source); err != nil {
			return err
		}
	}

	sharedGustCache := filepath.Join(c.root, "zig-gust-cache")
	envFor := func(v variation, tag string) []string {
		env := baseEnv(filepath.Join(c.root, "home-"+tag), sharedGustCache, filepath.Join(c.root, "zgc-"+tag), v.tz, v.locale)
		env = append(env, "GUST_ZIG="+c.zig)
		if v.hasSDE {
			env = append(env, "SOURCE_DATE_EPOCH="+v.epoch)
		}
		return env
	}

	// Verify reproducible modes empirically supported by Zig 0.17.1:
	// -Osmall, -Osafe -fstrip, and -Odebug -fstrip -j1.
	modes := []struct {
		label string
		flags []string
	}{
		{"small", []string{"-Osmall"}},
		{"safe-strip", []string{"-Osafe", "-fstrip"}},
		{"debug-strip-j1", []string{"-Odebug", "-fstrip", "-j1"}},
	}

	tool, err := zig.Discover(ctx, c.zig, filepath.Join(c.root, "discover"))
	if err != nil {
		return fmt.Errorf("zig discover: %w", err)
	}
	toolID, err := tool.Fingerprint(filepath.Join(c.root, "discover"))
	if err != nil {
		return fmt.Errorf("zig fingerprint: %w", err)
	}
	workerStore, err := store.Open(filepath.Join(c.root, "worker-store"))
	if err != nil {
		return err
	}
	clientStore, err := store.Open(filepath.Join(c.root, "client-store"))
	if err != nil {
		return err
	}

	for _, mode := range modes {
		plainAName := "plain-" + mode.label + ".o"
		plainBName := "plain-" + mode.label + ".o"
		gustAName := "gust-" + mode.label + ".o"
		gustBName := "gust-" + mode.label + ".o"
		plainA := filepath.Join(varA.dir, plainAName)
		plainB := filepath.Join(varB.dir, plainBName)
		gustA := filepath.Join(varA.dir, gustAName)
		gustB := filepath.Join(varB.dir, gustBName)
		baseArgs := append([]string{"build-obj", "mod.zig"}, mode.flags...)
		baseArgs = append(baseArgs, "-target", "x86_64-linux-musl", "-mcpu", "baseline")

		if _, stderr, err := runIn(ctx, varA.dir, envFor(varA, "pa-"+mode.label), varA.umask, c.zig, append(append([]string(nil), baseArgs...), "--cache-dir", ".cache-pa-"+mode.label, "-femit-bin="+plainAName)...); err != nil {
			return fmt.Errorf("plain zig %s A: %w: %s", mode.label, err, stderr)
		}
		if _, stderr, err := runIn(ctx, varB.dir, envFor(varB, "pb-"+mode.label), varB.umask, c.zig, append(append([]string(nil), baseArgs...), "--cache-dir", ".cache-pb-"+mode.label, "-femit-bin="+plainBName)...); err != nil {
			return fmt.Errorf("plain zig %s B: %w: %s", mode.label, err, stderr)
		}
		if err := c.assertEqual("zig plain A vs B ("+mode.label+")", plainA, plainB); err != nil {
			return err
		}

		// Gust cold compile in varA.
		_, stderrA, err := runIn(ctx, varA.dir, envFor(varA, "ga-"+mode.label), varA.umask, c.gust, append([]string{"--local", "--trace=json", "zig"}, append(append([]string(nil), baseArgs...), "--cache-dir", ".cache-ga-"+mode.label, "-femit-bin="+gustAName)...)...)
		if err != nil {
			return fmt.Errorf("gust zig %s A: %w: %s", mode.label, err, stderrA)
		}
		evA, err := parseEvents(stderrA)
		if err != nil {
			return err
		}
		keyA, err := actionKey(evA, "local")
		if err != nil {
			return fmt.Errorf("gust zig %s A: %w\n%s", mode.label, err, stderrA)
		}
		if err := c.assertEqual("zig plain vs gust cold ("+mode.label+")", plainA, gustA); err != nil {
			return err
		}

		// Gust warm cache hit in varB (different dir, TZ, locale, umask).
		_, stderrB, err := runIn(ctx, varB.dir, envFor(varB, "gb-"+mode.label), varB.umask, c.gust, append([]string{"--local", "--trace=json", "zig"}, append(append([]string(nil), baseArgs...), "--cache-dir", ".cache-gb-"+mode.label, "-femit-bin="+gustBName)...)...)
		if err != nil {
			return fmt.Errorf("gust zig %s B: %w: %s", mode.label, err, stderrB)
		}
		evB, err := parseEvents(stderrB)
		if err != nil {
			return err
		}
		keyB, err := actionKey(evB, "hit")
		if err != nil {
			return fmt.Errorf("gust zig %s B expected cross-path cache hit: %w\n%s", mode.label, err, stderrB)
		}
		if keyA != keyB {
			return fmt.Errorf("zig %s: cache key changed across paths (%s vs %s)", mode.label, keyA, keyB)
		}
		if err := c.assertEqual("zig plain vs gust warm hit ("+mode.label+")", plainA, gustB); err != nil {
			return err
		}

		// Compile on an offline worker in a distinct temporary directory and
		// verify the produced object is byte-for-byte identical to plain zig.
		workerObj, err := c.compileOnWorker(ctx, tool, toolID, workerStore, clientStore, varA.dir, append(append([]string(nil), baseArgs...), "--listen=-"), varA.epoch)
		if err != nil {
			return fmt.Errorf("zig worker %s: %w", mode.label, err)
		}
		if err := c.assertEqual("zig plain vs worker ("+mode.label+")", plainA, workerObj); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "PASS  zig build-obj %s (plain, cold, cross-path hit, worker)\n", mode.label)
	}

	// Verify SOURCE_DATE_EPOCH cache-key isolation and malformed pass-through.
	sdeCache := filepath.Join(c.root, "zig-sde-cache")
	keys := map[string]string{}
	for _, epoch := range []string{"unset", "0", "1000", "2000"} {
		env := baseEnv(filepath.Join(c.root, "home-sde-"+epoch), sdeCache, filepath.Join(c.root, "zgc-sde-"+epoch), "UTC", "C")
		env = append(env, "GUST_ZIG="+c.zig)
		if epoch != "unset" {
			env = append(env, "SOURCE_DATE_EPOCH="+epoch)
		}
		outObj := "sde-" + epoch + ".o"
		_, stderr, err := runIn(ctx, varA.dir, env, 0o022, c.gust, "--local", "--trace=json", "zig", "build-obj", "mod.zig", "-Osmall", "-target", "x86_64-linux-musl", "-mcpu", "baseline", "--cache-dir", ".cache-sde-"+epoch, "-femit-bin="+outObj)
		if err != nil {
			return fmt.Errorf("zig SOURCE_DATE_EPOCH=%s: %w: %s", epoch, err, stderr)
		}
		ev, err := parseEvents(stderr)
		if err != nil {
			return err
		}
		k, err := actionKey(ev, "local")
		if err != nil {
			return fmt.Errorf("zig SOURCE_DATE_EPOCH=%s expected fresh local compile: %w\n%s", epoch, err, stderr)
		}
		for prev, prevKey := range keys {
			if prevKey == k {
				return fmt.Errorf("zig SOURCE_DATE_EPOCH=%s collided with %s (key %s)", epoch, prev, k)
			}
		}
		keys[epoch] = k
	}
	badEnv := baseEnv(filepath.Join(c.root, "home-sde-bad"), sdeCache, filepath.Join(c.root, "zgc-sde-bad"), "UTC", "C")
	badEnv = append(badEnv, "GUST_ZIG="+c.zig, "SOURCE_DATE_EPOCH=not-a-timestamp")
	_, badStderr, err := runIn(ctx, varA.dir, badEnv, 0o022, c.gust, "--local", "--trace=json", "zig", "build-obj", "mod.zig", "-Osmall", "-target", "x86_64-linux-musl", "-mcpu", "baseline", "--cache-dir", ".cache-sde-bad", "-femit-bin=sde-bad.o")
	if err != nil {
		return fmt.Errorf("zig malformed SOURCE_DATE_EPOCH pass-through failed: %w: %s", err, badStderr)
	}
	badEv, err := parseEvents(badStderr)
	if err != nil {
		return err
	}
	passed := false
	for _, e := range badEv {
		if e.Event == "pass" {
			passed = true
		}
	}
	if !passed {
		return fmt.Errorf("zig malformed SOURCE_DATE_EPOCH did not pass through: %+v", badEv)
	}
	fmt.Fprintln(c.out, "PASS  zig SOURCE_DATE_EPOCH cache-key isolation and malformed pass-through")

	// Check examples/zig build graph reproducibility across two directories.
	if err := c.checkZigGraph(ctx, tool.Version, varA, varB); err != nil {
		return err
	}
	return nil
}

func (c *config) checkZigGraph(ctx context.Context, version string, varA, varB variation) error {
	opt := "small"
	if strings.HasPrefix(version, "0.16.") {
		opt = "ReleaseSmall"
	}
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	src := filepath.Join(repo, "examples", "zig")
	if _, err := os.Stat(filepath.Join(src, "build.zig")); err != nil {
		return fmt.Errorf("missing examples/zig fixture: %w", err)
	}
	graphCache := filepath.Join(c.root, "zig-graph-cache")
	build := func(v variation, tag string, useGust bool, outDir string) ([]jsonEvent, error) {
		dirName := "graph-" + tag
		if tag == "warm" {
			dirName = "graph-much-longer-build-path-warm"
		}
		dir := filepath.Join(c.root, dirName)
		if err := copyTree(src, dir); err != nil {
			return nil, err
		}
		// Zig needs most of a minute to fill an empty global cache. It holds
		// the build runner, not the project's results.
		env := baseEnv(filepath.Join(c.root, "home-graph-"+tag), graphCache, filepath.Join(c.root, "zgc-graph"), v.tz, v.locale)
		env = append(env, "GUST_ZIG="+c.zig, "SOURCE_DATE_EPOCH="+v.epoch)
		var name string
		var args []string
		if useGust {
			name = c.gust
			args = []string{"--local", "--trace=json", "zig", "build", "-Doptimize=" + opt, "-p", outDir}
		} else {
			name = c.zig
			args = []string{"build", "-Doptimize=" + opt, "-p", outDir}
		}
		_, stderr, err := runIn(ctx, dir, env, v.umask, name, args...)
		if err != nil {
			return nil, fmt.Errorf("zig graph %s: %w: %s", tag, err, stderr)
		}
		if !useGust {
			return nil, nil
		}
		return parseEvents(stderr)
	}
	outPlain := filepath.Join(c.root, "graph-out-plain")
	outCold := filepath.Join(c.root, "graph-out-cold")
	outWarm := filepath.Join(c.root, "graph-out-warm")
	if _, err := build(varA, "plain", false, outPlain); err != nil {
		return err
	}
	evCold, err := build(varA, "cold", true, outCold)
	if err != nil {
		return err
	}
	evWarm, err := build(varB, "warm", true, outWarm)
	if err != nil {
		return err
	}
	var warmHits, warmLocal int64
	for _, e := range evWarm {
		if e.Event == "summary" {
			warmHits, warmLocal = e.Hits, e.Local
		}
	}
	if warmHits != 4 || warmLocal != 0 {
		return fmt.Errorf("zig graph warm cross-path expected 4 hits / 0 local, got hits=%d local=%d (cold=%+v warm=%+v)", warmHits, warmLocal, evCold, evWarm)
	}
	for _, bin := range []string{"north", "east", "south", "west"} {
		if err := c.assertEqual("zig graph plain vs cold ("+bin+")", filepath.Join(outPlain, "bin", bin), filepath.Join(outCold, "bin", bin)); err != nil {
			return err
		}
		if err := c.assertEqual("zig graph plain vs warm ("+bin+")", filepath.Join(outPlain, "bin", bin), filepath.Join(outWarm, "bin", bin)); err != nil {
			return err
		}
	}
	fmt.Fprintf(c.out, "PASS  zig build graph -Doptimize=%s (plain, cold, cross-path 4/4 hits)\n", opt)
	return nil
}

func (c *config) compileOnWorker(ctx context.Context, tool zig.Tool, toolID string, server, client *store.Store, dir string, args []string, epoch string) (string, error) {
	oldSDE, hadSDE := os.LookupEnv("SOURCE_DATE_EPOCH")
	if err := os.Setenv("SOURCE_DATE_EPOCH", epoch); err != nil {
		return "", err
	}
	p, err := zig.PlanCompile(tool, toolID, dir, args, true)
	if hadSDE {
		_ = os.Setenv("SOURCE_DATE_EPOCH", oldSDE)
	} else {
		_ = os.Unsetenv("SOURCE_DATE_EPOCH")
	}
	if err != nil {
		return "", err
	}
	// Put a decoy SOURCE_DATE_EPOCH in the process env while the worker runs.
	// The worker must compile using p.SourceDateEpoch instead.
	decoyOld, decoyHad := os.LookupEnv("SOURCE_DATE_EPOCH")
	_ = os.Setenv("SOURCE_DATE_EPOCH", "123456")
	defer func() {
		if decoyHad {
			_ = os.Setenv("SOURCE_DATE_EPOCH", decoyOld)
		} else {
			_ = os.Unsetenv("SOURCE_DATE_EPOCH")
		}
	}()
	// Ensure worker resolves the exact Zig toolchain without downloading.
	oldPath := os.Getenv("PATH")
	binDir := filepath.Join(c.root, "worker-bin")
	_ = os.MkdirAll(binDir, 0700)
	link := filepath.Join(binDir, "zig")
	if _, err := os.Lstat(link); os.IsNotExist(err) {
		if err := os.Symlink(tool.Exe, link); err != nil {
			return "", err
		}
	}
	_ = os.Setenv("PATH", binDir)
	defer os.Setenv("PATH", oldPath)

	left, right := net.Pipe()
	done := make(chan error, 1)
	go func() {
		defer right.Close()
		done <- worker.Serve(ctx, server, right, right)
	}()
	conn := worker.NewConn(left, left)
	h := worker.Hello{Protocol: worker.Protocol, Version: tool.Version, ToolID: toolID}
	if err := conn.Start(h); err != nil {
		_ = left.Close()
		<-done
		return "", err
	}
	out, err := conn.Submit(client, p)
	_ = left.Close()
	if sErr := <-done; err == nil && sErr != nil {
		err = sErr
	}
	if err != nil {
		return "", err
	}
	primary, err := p.Primary(out.Result.Files)
	if err != nil {
		return "", err
	}
	return client.Blob(primary.Hash), nil
}

func (c *config) checkTraditional(ctx context.Context) error {
	cc, ccErr := exec.LookPath("cc")
	cxx, cxxErr := exec.LookPath("c++")
	if ccErr != nil || cxxErr != nil {
		fmt.Fprintln(c.out, "SKIP  traditional C/C++ (cc or c++ unavailable)")
		return nil
	}
	varA := variation{name: "a", dir: filepath.Join(c.root, "trad-a"), tz: "UTC", locale: "C", umask: 0o022, epoch: "1700000000", hasSDE: true}
	varB := variation{name: "b", dir: filepath.Join(c.root, "trad-much-longer-build-path-b"), tz: "Pacific/Auckland", locale: "C.UTF-8", umask: 0o077, epoch: "1700000000", hasSDE: true}
	const cSrc = `const char *when(void) { return __DATE__ " " __TIME__; }
const char *where(void) { return __FILE__; }
int answer(void) { return 42; }
`
	const cppSrc = `#include <stdio.h>
extern "C" int answer(void);
int main() { printf("%d\n", answer()); return 0; }
`
	for _, v := range []variation{varA, varB} {
		if err := writeFile(filepath.Join(v.dir, "unit.c"), cSrc); err != nil {
			return err
		}
		if err := writeFile(filepath.Join(v.dir, "main.cpp"), cppSrc); err != nil {
			return err
		}
	}
	ccacheDir := filepath.Join(c.root, "ccache")
	ccacheConf := filepath.Join(c.root, "ccache.conf")
	_ = writeFile(ccacheConf, "")
	envFor := func(v variation, tag string) []string {
		env := baseEnv(filepath.Join(c.root, "home-trad-"+tag), filepath.Join(c.root, "gust-trad"), filepath.Join(c.root, "zgc-trad"), v.tz, v.locale)
		env = append(env, "CCACHE_DIR="+ccacheDir, "CCACHE_CONFIGPATH="+ccacheConf)
		if v.hasSDE {
			env = append(env, "SOURCE_DATE_EPOCH="+v.epoch)
		}
		return env
	}

	// 1. Direct cc SOURCE_DATE_EPOCH isolation and malformed rejection.
	var prevObj string
	for _, epoch := range []string{"1000", "2000"} {
		v := varA
		v.epoch = epoch
		plainObj := filepath.Join(c.root, "cc-plain-"+epoch+".o")
		gustObj := filepath.Join(c.root, "cc-gust-"+epoch+".o")
		flags := []string{"-g", "-ffile-prefix-map=" + v.dir + "=/src", "-c", "unit.c", "-o"}
		if _, stderr, err := runIn(ctx, v.dir, envFor(v, "cp-"+epoch), v.umask, cc, append(append([]string(nil), flags...), plainObj)...); err != nil {
			return fmt.Errorf("plain cc SDE=%s: %w: %s", epoch, err, stderr)
		}
		if _, stderr, err := runIn(ctx, v.dir, envFor(v, "cg-"+epoch), v.umask, c.gust, append([]string{"cc"}, append(append([]string(nil), flags...), gustObj)...)...); err != nil {
			return fmt.Errorf("gust cc SDE=%s: %w: %s", epoch, err, stderr)
		}
		if err := c.assertEqual("cc plain vs gust (SDE="+epoch+")", plainObj, gustObj); err != nil {
			return err
		}
		if prevObj != "" {
			ha, _ := sha256File(prevObj)
			hb, _ := sha256File(gustObj)
			if ha == hb {
				return fmt.Errorf("gust cc returned identical object for SOURCE_DATE_EPOCH=1000 and 2000")
			}
		}
		prevObj = gustObj
	}
	for _, bad := range []string{"", "not-a-timestamp"} {
		env := append(envFor(varA, "bad"), "SOURCE_DATE_EPOCH="+bad)
		_, _, err := runIn(ctx, varA.dir, env, 0o022, c.gust, "cc", "-c", "unit.c", "-o", filepath.Join(c.root, "bad.o"))
		if err == nil {
			return fmt.Errorf("gust cc unexpectedly accepted malformed SOURCE_DATE_EPOCH=%q", bad)
		}
	}
	fmt.Fprintln(c.out, "PASS  cc SOURCE_DATE_EPOCH isolation and malformed rejection")

	// 2. Cross-path reproducibility with -ffile-prefix-map across varA and varB.
	plainA := filepath.Join(c.root, "cc-map-plain-a.o")
	gustA := filepath.Join(c.root, "cc-map-gust-a.o")
	gustB := filepath.Join(c.root, "cc-map-gust-b.o")
	flagsA := []string{"-g", "-ffile-prefix-map=" + varA.dir + "=/src", "-c", "unit.c", "-o"}
	flagsB := []string{"-g", "-ffile-prefix-map=" + varB.dir + "=/src", "-c", "unit.c", "-o"}
	if _, stderr, err := runIn(ctx, varA.dir, envFor(varA, "ma"), varA.umask, cc, append(append([]string(nil), flagsA...), plainA)...); err != nil {
		return fmt.Errorf("plain cc map A: %w: %s", err, stderr)
	}
	if _, stderr, err := runIn(ctx, varA.dir, envFor(varA, "mga"), varA.umask, c.gust, append([]string{"cc"}, append(append([]string(nil), flagsA...), gustA)...)...); err != nil {
		return fmt.Errorf("gust cc map A: %w: %s", err, stderr)
	}
	if _, stderr, err := runIn(ctx, varB.dir, envFor(varB, "mgb"), varB.umask, c.gust, append([]string{"cc"}, append(append([]string(nil), flagsB...), gustB)...)...); err != nil {
		return fmt.Errorf("gust cc map B: %w: %s", err, stderr)
	}
	if err := c.assertEqual("cc -ffile-prefix-map plain vs gust A", plainA, gustA); err != nil {
		return err
	}
	if err := c.assertEqual("cc -ffile-prefix-map gust A vs gust B", gustA, gustB); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "PASS  cc -g -ffile-prefix-map across paths, TZ, locale and umask")

	// 3. Make preserving BUILD_PATH_PREFIX_MAP (including escapes) and reproducing objects.
	if _, err := exec.LookPath("make"); err == nil {
		const makefile = `all: unit.o
	@printf '%s' "$$BUILD_PATH_PREFIX_MAP" > bpm.txt
unit.o: unit.c
	@$(CC) -g -ffile-prefix-map=$(CURDIR)=/src -c unit.c -o unit.o
`
		const bpm = "dst%.a%+b%#c=/src%.x%+y%#z:.=/build/pkg"
		for _, v := range []variation{varA, varB} {
			if err := writeFile(filepath.Join(v.dir, "Makefile"), makefile); err != nil {
				return err
			}
			env := append(envFor(v, "mk-"+v.name), "BUILD_PATH_PREFIX_MAP="+bpm)
			if _, stderr, err := runIn(ctx, v.dir, env, v.umask, c.gust, "make", "-B", "CC="+cc); err != nil {
				return fmt.Errorf("gust make %s: %w: %s", v.name, err, stderr)
			}
			gotBPM, err := os.ReadFile(filepath.Join(v.dir, "bpm.txt"))
			if err != nil || string(gotBPM) != bpm {
				return fmt.Errorf("make %s: BUILD_PATH_PREFIX_MAP=%q, want %q", v.name, gotBPM, bpm)
			}
		}
		if err := c.assertEqual("make unit.o A vs B", filepath.Join(varA.dir, "unit.o"), filepath.Join(varB.dir, "unit.o")); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "PASS  make BUILD_PATH_PREFIX_MAP preservation and cross-path object")
	}

	// 4. Ninja cross-path reproducibility.
	if _, err := exec.LookPath("ninja"); err == nil {
		for _, v := range []variation{varA, varB} {
			ninjaFile := fmt.Sprintf("rule compile_c\n  command = cc -g -ffile-prefix-map=%s=/src -c $in -o $out\nbuild ninja.o: compile_c unit.c\n", v.dir)
			if err := writeFile(filepath.Join(v.dir, "build.ninja"), ninjaFile); err != nil {
				return err
			}
			if _, stderr, err := runIn(ctx, v.dir, envFor(v, "nj-"+v.name), v.umask, c.gust, "ninja"); err != nil {
				return fmt.Errorf("gust ninja %s: %w: %s", v.name, err, stderr)
			}
		}
		if err := c.assertEqual("ninja ninja.o A vs B", filepath.Join(varA.dir, "ninja.o"), filepath.Join(varB.dir, "ninja.o")); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "PASS  ninja cross-path -g -ffile-prefix-map object")
	}

	// 5. CMake configure + build cross-path reproducibility (no launcher leak in object).
	if _, err := exec.LookPath("cmake"); err == nil {
		if _, err := exec.LookPath("ninja"); err == nil {
			const cmakeLists = `cmake_minimum_required(VERSION 3.17)
project(gust_repro LANGUAGES C CXX)
add_library(unit OBJECT unit.c)
target_compile_options(unit PRIVATE -g -ffile-prefix-map=${CMAKE_CURRENT_SOURCE_DIR}=/src)
`
			for _, v := range []variation{varA, varB} {
				if err := writeFile(filepath.Join(v.dir, "CMakeLists.txt"), cmakeLists); err != nil {
					return err
				}
				env := envFor(v, "cm-"+v.name)
				if _, stderr, err := runIn(ctx, v.dir, env, v.umask, c.gust, "cmake", "-S", ".", "-B", "build", "-G", "Ninja"); err != nil {
					return fmt.Errorf("gust cmake configure %s: %w: %s", v.name, err, stderr)
				}
				if _, stderr, err := runIn(ctx, v.dir, env, v.umask, c.gust, "cmake", "--build", "build"); err != nil {
					return fmt.Errorf("gust cmake build %s: %w: %s", v.name, err, stderr)
				}
			}
			objA := filepath.Join(varA.dir, "build", "CMakeFiles", "unit.dir", "unit.c.o")
			objB := filepath.Join(varB.dir, "build", "CMakeFiles", "unit.dir", "unit.c.o")
			if err := c.assertEqual("cmake unit.c.o A vs B", objA, objB); err != nil {
				return err
			}
			fmt.Fprintln(c.out, "PASS  cmake configure+build cross-path -g -ffile-prefix-map object")
		}
	}

	// 6. rustc cross-path reproducibility with --remap-path-prefix.
	if rustc, err := exec.LookPath("rustc"); err == nil {
		const rsSrc = `fn main() { println!("{}", file!()); }
`
		for _, v := range []variation{varA, varB} {
			if err := writeFile(filepath.Join(v.dir, "main.rs"), rsSrc); err != nil {
				return err
			}
		}
		plainA := filepath.Join(c.root, "rs-plain-a")
		gustA := filepath.Join(c.root, "rs-gust-a")
		gustB := filepath.Join(c.root, "rs-gust-b")
		rFlagsA := []string{"-g", "--remap-path-prefix=" + varA.dir + "=/src", "main.rs", "-o"}
		rFlagsB := []string{"-g", "--remap-path-prefix=" + varB.dir + "=/src", "main.rs", "-o"}
		if _, stderr, err := runIn(ctx, varA.dir, envFor(varA, "rp"), varA.umask, rustc, append(append([]string(nil), rFlagsA...), plainA)...); err != nil {
			return fmt.Errorf("plain rustc: %w: %s", err, stderr)
		}
		if _, stderr, err := runIn(ctx, varA.dir, envFor(varA, "rga"), varA.umask, c.gust, append([]string{"rustc"}, append(append([]string(nil), rFlagsA...), gustA)...)...); err != nil {
			return fmt.Errorf("gust rustc A: %w: %s", err, stderr)
		}
		if _, stderr, err := runIn(ctx, varB.dir, envFor(varB, "rgb"), varB.umask, c.gust, append([]string{"rustc"}, append(append([]string(nil), rFlagsB...), gustB)...)...); err != nil {
			return fmt.Errorf("gust rustc B: %w: %s", err, stderr)
		}
		if err := c.assertEqual("rustc plain vs gust A", plainA, gustA); err != nil {
			return err
		}
		if err := c.assertEqual("rustc gust A vs gust B", gustA, gustB); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "PASS  rustc -g --remap-path-prefix across paths, TZ, locale and umask")
	}

	_ = cxx
	return nil
}

func (c *config) checkSelf(ctx context.Context) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	revOut, err := exec.CommandContext(ctx, "git", "rev-parse", "--short=12", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	rev := strings.TrimSpace(string(revOut))
	versionBytes, err := os.ReadFile(filepath.Join(repo, "VERSION"))
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(versionBytes))

	cloneA := filepath.Join(c.root, "self-a")
	cloneB := filepath.Join(c.root, "self-much-longer-checkout-path-b")
	for _, dst := range []string{cloneA, cloneB} {
		if _, stderr, err := runIn(ctx, repo, os.Environ(), 0o022, "git", "clone", "-q", repo, dst); err != nil {
			return fmt.Errorf("git clone %s: %w: %s", dst, err, stderr)
		}
	}

	targets := []string{"linux_amd64"}
	if c.allTargets {
		targets = []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"}
	}
	for _, target := range targets {
		goos, goarch, _ := strings.Cut(target, "_")
		outA := filepath.Join(c.root, "self-out-a-"+target)
		outB := filepath.Join(c.root, "self-out-b-"+target)
		buildOne := func(dir, out, tz, locale, tag string, umask int) error {
			env := baseEnv(filepath.Join(c.root, "self-home-"+tag), filepath.Join(c.root, "self-gcache-"+tag), filepath.Join(c.root, "self-zgc-"+tag), tz, locale)
			env = append(env,
				"GOCACHE="+filepath.Join(c.root, "self-gocache-"+tag),
				"GUST_BUILD_SHIM=on",
				"GOOS="+goos,
				"GOARCH="+goarch,
				"VERSION="+version,
				"REVISION="+rev,
				"SOURCE_DATE_EPOCH=1700000000",
			)
			_, stderr, err := runIn(ctx, dir, env, umask, "bash", filepath.Join(dir, "scripts", "build.sh"), out)
			if err != nil {
				return fmt.Errorf("self build %s (%s): %w: %s", target, tag, err, stderr)
			}
			return nil
		}
		if err := buildOne(cloneA, outA, "UTC", "C", target+"-a", 0o022); err != nil {
			return err
		}
		if err := buildOne(cloneB, outB, "Pacific/Auckland", "C.UTF-8", target+"-b", 0o077); err != nil {
			return err
		}
		if err := c.assertEqual("gust self "+target, outA, outB); err != nil {
			return err
		}
		sum, _ := sha256File(outA)
		fmt.Fprintf(c.out, "PASS  gust self-reproducible %s (sha256 %.12s)\n", target, sum)
	}
	return nil
}

func run(args []string, out io.Writer) error {
	var c config
	var limit time.Duration
	fs := flag.NewFlagSet("reprocheck", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(out, usage) }
	fs.StringVar(&c.gust, "gust", "bin/gust", "Gust binary")
	fs.StringVar(&c.zig, "zig", "", "Zig binary")
	fs.BoolVar(&c.self, "self", false, "Verify Gust itself builds reproducibly")
	fs.BoolVar(&c.allTargets, "all-targets", false, "With --self, check all four release targets")
	fs.BoolVar(&c.noTraditional, "no-traditional", false, "Skip C/C++/Rust checks")
	fs.DurationVar(&limit, "timeout", 10*time.Minute, "time limit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || limit <= 0 {
		return errors.New("unexpected arguments or invalid timeout. See --help")
	}
	if c.allTargets && !c.self {
		return errors.New("--all-targets requires --self")
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return errors.New("use scripts/headless.sh to run reprocheck")
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c.out = out

	var err error
	if c.gust, err = exec.LookPath(c.gust); err != nil {
		return fmt.Errorf("build Gust with make build or pass --gust: %w", err)
	}
	if c.gust, err = filepath.Abs(c.gust); err != nil {
		return err
	}
	if c.zig == "" {
		c.zig = os.Getenv("GUST_ZIG")
	}
	if c.zig == "" {
		c.zig = "zig"
	}
	if c.zig, err = exec.LookPath(c.zig); err != nil {
		return err
	}
	if c.zig, err = filepath.EvalSymlinks(c.zig); err != nil {
		return err
	}
	c.diffoscopePath, _ = exec.LookPath("diffoscope")

	c.root, err = os.MkdirTemp("", "gust-repro-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(c.root)
	if resolved, err := filepath.EvalSymlinks(c.root); err == nil {
		c.root = resolved
	}

	if err := c.checkZig(ctx); err != nil {
		return err
	}
	if !c.noTraditional {
		if err := c.checkTraditional(ctx); err != nil {
			return err
		}
	}
	if c.self {
		if err := c.checkSelf(ctx); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "reprocheck:", err)
		os.Exit(1)
	}
}
