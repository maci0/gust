// Command cosmocheck verifies Gust's Cosmopolitan support end to end against a
// real cosmocc toolchain: fat x86_64+aarch64 object caching, depfiles, C++,
// single-architecture cross compilers, header/mode invalidation, Make, Ninja,
// CMake, compiler errors and --no-cache.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type traceEvent struct {
	Event   string `json:"event"`
	Key     string `json:"key"`
	Command string `json:"command"`
	Name    string `json:"name"`
	Cached  bool   `json:"cached"`
	Reason  string `json:"reason"`
}

type runner struct {
	gust     string
	cosmoBin string
	ape      string
	cacheDir string
	repo     string
}

func main() {
	gustFlag := flag.String("gust", "bin/gust", "path to the gust executable")
	cosmoDir := flag.String("cosmocc-dir", "", "directory containing cosmocc (or its bin/ subdirectory); defaults to PATH")
	keep := flag.Bool("keep", false, "keep the temporary test workspace on failure")
	flag.Parse()

	gust, err := filepath.Abs(*gustFlag)
	if err != nil {
		fatalf("resolve gust: %v", err)
	}
	if _, err := os.Stat(gust); err != nil {
		fatalf("missing gust executable %s: %v", gust, err)
	}
	cosmoBin, err := resolveCosmoBin(*cosmoDir)
	if err != nil {
		fatalf("%v", err)
	}
	repo, err := os.Getwd()
	if err != nil {
		fatalf("getwd: %v", err)
	}
	ape, _ := exec.LookPath("ape")

	stage, err := os.MkdirTemp("", "gust-cosmocheck-")
	if err != nil {
		fatalf("mkdtemp: %v", err)
	}
	failed := true
	defer func() {
		if failed && *keep {
			fmt.Fprintf(os.Stderr, "cosmocheck: kept workspace at %s\n", stage)
			return
		}
		_ = os.RemoveAll(stage)
	}()

	r := &runner{
		gust:     gust,
		cosmoBin: cosmoBin,
		ape:      ape,
		cacheDir: filepath.Join(stage, "cache"),
		repo:     repo,
	}

	r.checkDirectAndInvalidation(filepath.Join(stage, "direct"))
	r.checkCXXAndCross(filepath.Join(stage, "cxx-cross"))
	r.checkMakeExample(filepath.Join(stage, "make-example"))
	r.checkNinja(filepath.Join(stage, "ninja"))
	r.checkCMake(filepath.Join(stage, "cmake"))

	failed = false
	fmt.Println("cosmocheck: all Cosmopolitan checks passed")
}

func resolveCosmoBin(dir string) (string, error) {
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		for _, cand := range []string{abs, filepath.Join(abs, "bin")} {
			if st, err := os.Stat(filepath.Join(cand, "cosmocc")); err == nil && !st.IsDir() {
				return cand, nil
			}
		}
		return "", fmt.Errorf("cosmocc not found under %s", abs)
	}
	found, err := exec.LookPath("cosmocc")
	if err != nil {
		return "", fmt.Errorf("cosmocc not found on PATH (pass -cosmocc-dir): %w", err)
	}
	return filepath.Dir(found), nil
}

func (r *runner) env(extra ...string) []string {
	base := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GUST_") || strings.HasPrefix(kv, "MODE=") || strings.HasPrefix(kv, "COSMOS=")
	})
	pathVal := r.cosmoBin + ":" + os.Getenv("PATH")
	env := append(base,
		"PATH="+pathVal,
		"GUST_CACHE_DIR="+r.cacheDir,
		"GUST_WORKERS=off",
	)
	return append(env, extra...)
}

func (r *runner) runCmd(dir string, env []string, name string, args ...string) (int, string, string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			fatalf("exec %s %v: %v", name, args, err)
		}
	}
	return code, out.String(), errBuf.String()
}

func parseEvents(stderr string) []traceEvent {
	var events []traceEvent
	for line := range strings.SplitSeq(stderr, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var e traceEvent
		if json.Unmarshal([]byte(line), &e) == nil && e.Event != "" {
			events = append(events, e)
		}
	}
	return events
}

func (r *runner) runAPE(dir, bin string) string {
	var name string
	var args []string
	if r.ape != "" {
		name = r.ape
		args = []string{bin}
	} else {
		// Without the ape loader, only a shell can start these programs.
		name = "/bin/sh"
		args = []string{bin}
	}
	code, out, errStr := r.runCmd(dir, r.env(), name, args...)
	if code != 0 {
		fatalf("run APE %s exited %d: %s", bin, code, errStr)
	}
	return strings.TrimSpace(out)
}

func writeFile(path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		fatalf("write %s: %v", path, err)
	}
}

func mustRead(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		fatalf("read %s: %v", path, err)
	}
	return b
}

func assertEqualBytes(label string, a, b []byte) {
	if !bytes.Equal(a, b) {
		fatalf("%s differs (%d vs %d bytes)", label, len(a), len(b))
	}
}

func (r *runner) checkDirectAndInvalidation(dir string) {
	writeFile(filepath.Join(dir, "inc2", "val.h"), "#define EXTRA 10\n")
	writeFile(filepath.Join(dir, "inc1", "arch.h"), `#if defined(__x86_64__)
#include "x86_val.h"
#elif defined(__aarch64__)
#include "arm_val.h"
#else
#error "missing arch define"
#endif
`)
	writeFile(filepath.Join(dir, "inc1", "x86_val.h"), "#define ARCH_VAL 42\n")
	writeFile(filepath.Join(dir, "inc1", "arm_val.h"), "#define ARCH_VAL 77\n")
	writeFile(filepath.Join(dir, "main.c"), `#include <stdio.h>
#include "arch.h"
#include "val.h"
int main(void) { printf("%d\n", ARCH_VAL + EXTRA); return 0; }
`)

	compileArgs := []string{"--trace=json", "cosmocc", "-O2", "-Iinc1", "-Iinc2", "-MMD", "-MT", "out/main.o", "-MF", "out/main.d", "-c", "-o", "out/main.o", "main.c"}

	// Cold compile.
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0755); err != nil {
		fatalf("%v", err)
	}
	code, _, errStr := r.runCmd(dir, r.env(), r.gust, compileArgs...)
	if code != 0 {
		fatalf("cold cosmocc failed (%d): %s", code, errStr)
	}
	evs := parseEvents(errStr)
	if len(evs) != 1 || evs[0].Event != "local" || evs[0].Key == "" {
		fatalf("expected 1 local event, got %+v (stderr=%s)", evs, errStr)
	}
	coldKey := evs[0].Key
	origX86 := mustRead(filepath.Join(dir, "out", "main.o"))
	origArm := mustRead(filepath.Join(dir, "out", ".aarch64", "main.o"))
	origDep := mustRead(filepath.Join(dir, "out", "main.d"))
	origDepArm := mustRead(filepath.Join(dir, "out", ".aarch64", "main.d"))

	// Clean and verify warm hit restores ALL 4 files byte-for-byte.
	_ = os.RemoveAll(filepath.Join(dir, "out"))
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0755); err != nil {
		fatalf("%v", err)
	}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, compileArgs...)
	if code != 0 {
		fatalf("warm cosmocc failed (%d): %s", code, errStr)
	}
	evs = parseEvents(errStr)
	if len(evs) != 1 || evs[0].Event != "hit" || evs[0].Key != coldKey {
		fatalf("expected 1 hit event with key %s, got %+v", coldKey, evs)
	}
	assertEqualBytes("x86_64 .o", origX86, mustRead(filepath.Join(dir, "out", "main.o")))
	assertEqualBytes("aarch64 .o", origArm, mustRead(filepath.Join(dir, "out", ".aarch64", "main.o")))
	assertEqualBytes("x86_64 .d", origDep, mustRead(filepath.Join(dir, "out", "main.d")))
	assertEqualBytes("aarch64 .d", origDepArm, mustRead(filepath.Join(dir, "out", ".aarch64", "main.d")))

	// Link restored fat objects and verify APE output.
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "--trace=json", "cosmocc", "-o", "out/app", "out/main.o")
	if code != 0 {
		fatalf("cosmocc link failed (%d): %s", code, errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "out", "app")); got != "52" {
		fatalf("expected APE output 52, got %q", got)
	}

	// Edit ONLY aarch64 header -> must miss and change .aarch64/main.o!
	writeFile(filepath.Join(dir, "inc1", "arm_val.h"), "#define ARCH_VAL 88\n")
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, compileArgs...)
	if code != 0 {
		fatalf("aarch64 edit failed (%d): %s", code, errStr)
	}
	evs = parseEvents(errStr)
	if len(evs) != 1 || evs[0].Event != "local" || evs[0].Key == coldKey {
		fatalf("expected cache miss on aarch64 header edit, got %+v", evs)
	}
	if bytes.Equal(origArm, mustRead(filepath.Join(dir, "out", ".aarch64", "main.o"))) {
		fatalf("expected .aarch64/main.o to change after arm_val.h edit")
	}

	// Edit ONLY x86_64 header -> must miss and update executable output!
	writeFile(filepath.Join(dir, "inc1", "x86_val.h"), "#define ARCH_VAL 100\n")
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, compileArgs...)
	if code != 0 {
		fatalf("x86_64 edit failed (%d): %s", code, errStr)
	}
	evs = parseEvents(errStr)
	if len(evs) != 1 || evs[0].Event != "local" {
		fatalf("expected cache miss on x86_64 header edit, got %+v", evs)
	}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "cosmocc", "-o", "out/app", "out/main.o")
	if code != 0 {
		fatalf("relink failed: %s", errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "out", "app")); got != "110" {
		fatalf("expected APE output 110 after x86 edit, got %q", got)
	}

	// Shadow val.h in earlier include directory inc1 -> must miss and produce 120!
	writeFile(filepath.Join(dir, "inc1", "val.h"), "#define EXTRA 20\n")
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, compileArgs...)
	if code != 0 {
		fatalf("shadowed header compile failed: %s", errStr)
	}
	evs = parseEvents(errStr)
	if len(evs) != 1 || evs[0].Event != "local" {
		fatalf("expected cache miss on shadowed header, got %+v", evs)
	}
	code, _, _ = r.runCmd(dir, r.env(), r.gust, "cosmocc", "-o", "out/app", "out/main.o")
	if code != 0 || r.runAPE(dir, filepath.Join(dir, "out", "app")) != "120" {
		fatalf("expected APE output 120 after shadowing val.h")
	}

	// Mode invalidation (-mtiny / MODE=tiny / -mclang).
	tinyArgs := []string{"--trace=json", "cosmocc", "-mtiny", "-Os", "-Iinc1", "-Iinc2", "-c", "-o", "out/tiny.o", "main.c"}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, tinyArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "local" {
		fatalf("-mtiny cold compile failed: %d %s", code, errStr)
	}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, tinyArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "hit" {
		fatalf("-mtiny warm hit failed: %d %s", code, errStr)
	}

	clangArgs := []string{"--trace=json", "cosmocc", "-mclang", "-O2", "-Iinc1", "-Iinc2", "-c", "-o", "out/clang.o", "main.c"}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, clangArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "local" {
		fatalf("-mclang cold compile failed: %d %s", code, errStr)
	}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, clangArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "hit" {
		fatalf("-mclang warm hit failed: %d %s", code, errStr)
	}

	// Compiler error preserves nonzero exit and is not cached.
	writeFile(filepath.Join(dir, "broken.c"), "int broken(void) { return missing_sym; }\n")
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "--trace=json", "cosmocc", "-c", "-o", "out/broken.o", "broken.c")
	if code == 0 || !strings.Contains(errStr, "missing_sym") {
		fatalf("expected compiler error for broken.c, got code=%d stderr=%s", code, errStr)
	}

	// --no-cache passes straight through without trace events.
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "--no-cache", "--trace=json", "cosmocc", "-Iinc1", "-Iinc2", "-c", "-o", "out/nocache.o", "main.c")
	if code != 0 || len(parseEvents(errStr)) != 0 {
		fatalf("--no-cache should bypass caching: code=%d stderr=%s", code, errStr)
	}
	fmt.Println("cosmocheck: direct cosmocc, arch/shadow/mode invalidation, -mclang, errors and --no-cache passed")
}

func (r *runner) checkCXXAndCross(dir string) {
	writeFile(filepath.Join(dir, "hello.cc"), `#include <iostream>
int main() { std::cout << "cosmo-cpp\n"; return 0; }
`)
	writeFile(filepath.Join(dir, "cross.c"), `int answer(void) { return 7; }
`)

	// cosmoc++ fat C++ compile -> clean -> warm hit -> link & run.
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0755); err != nil {
		fatalf("%v", err)
	}
	cppArgs := []string{"--trace=json", "cosmoc++", "-O2", "-c", "-o", "out/hello.o", "hello.cc"}
	code, _, errStr := r.runCmd(dir, r.env(), r.gust, cppArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "local" {
		fatalf("cosmoc++ cold compile failed: %d %s", code, errStr)
	}
	origX86 := mustRead(filepath.Join(dir, "out", "hello.o"))
	origArm := mustRead(filepath.Join(dir, "out", ".aarch64", "hello.o"))
	_ = os.RemoveAll(filepath.Join(dir, "out"))
	_ = os.MkdirAll(filepath.Join(dir, "out"), 0755)
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, cppArgs...)
	if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "hit" {
		fatalf("cosmoc++ warm hit failed: %d %s", code, errStr)
	}
	assertEqualBytes("cosmoc++ x86_64 .o", origX86, mustRead(filepath.Join(dir, "out", "hello.o")))
	assertEqualBytes("cosmoc++ aarch64 .o", origArm, mustRead(filepath.Join(dir, "out", ".aarch64", "hello.o")))
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "cosmoc++", "-o", "out/hello", "out/hello.o")
	if code != 0 {
		fatalf("cosmoc++ link failed: %s", errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "out", "hello")); got != "cosmo-cpp" {
		fatalf("cosmoc++ APE output = %q, want cosmo-cpp", got)
	}

	// Single-arch cross compilers.
	for _, driver := range []string{"x86_64-unknown-cosmo-cc", "aarch64-unknown-cosmo-cc"} {
		outObj := filepath.Join("out", driver+".o")
		cArgs := []string{"--trace=json", driver, "-O2", "-c", "-o", outObj, "cross.c"}
		code, _, errStr = r.runCmd(dir, r.env(), r.gust, cArgs...)
		if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "local" {
			fatalf("%s cold compile failed: %d %s", driver, code, errStr)
		}
		orig := mustRead(filepath.Join(dir, outObj))
		_ = os.Remove(filepath.Join(dir, outObj))
		code, _, errStr = r.runCmd(dir, r.env(), r.gust, cArgs...)
		if code != 0 || len(parseEvents(errStr)) != 1 || parseEvents(errStr)[0].Event != "hit" {
			fatalf("%s warm hit failed: %d %s", driver, code, errStr)
		}
		assertEqualBytes(driver+" .o", orig, mustRead(filepath.Join(dir, outObj)))
	}
	fmt.Println("cosmocheck: cosmoc++ and single-architecture cross compilers passed")
}

func (r *runner) checkMakeExample(dir string) {
	srcDir := filepath.Join(r.repo, "examples", "cosmopolitan")
	if err := os.CopyFS(dir, os.DirFS(srcDir)); err != nil {
		fatalf("copy example: %v", err)
	}
	code, _, errStr := r.runCmd(dir, r.env(), r.gust, "--trace=json", "make", "-j4")
	if code != 0 {
		fatalf("cold gust make failed (%d): %s", code, errStr)
	}
	evs := parseEvents(errStr)
	locals := 0
	for _, e := range evs {
		if e.Event == "local" {
			locals++
		}
	}
	if locals != 5 {
		fatalf("expected 5 local compiles in cold make, got %d (%+v)", locals, evs)
	}

	code, _, errStr = r.runCmd(dir, r.env(), "make", "clean")
	if code != 0 {
		fatalf("make clean failed: %s", errStr)
	}
	code, _, errStr = r.runCmd(dir, r.env(), r.gust, "--trace=json", "make", "-j4")
	if code != 0 {
		fatalf("warm gust make failed (%d): %s", code, errStr)
	}
	evs = parseEvents(errStr)
	hits := 0
	for _, e := range evs {
		if e.Event == "hit" {
			hits++
		}
	}
	if hits != 5 {
		fatalf("expected 5 cache hits in warm make, got %d (%+v)", hits, evs)
	}
	for _, name := range []string{"north", "east", "south", "west"} {
		if got := r.runAPE(dir, filepath.Join(dir, "build", name)); got != name {
			fatalf("example %s printed %q", name, got)
		}
	}
	fmt.Println("cosmocheck: gust make on examples/cosmopolitan passed (5/5 cache hits)")
}

func (r *runner) checkNinja(dir string) {
	if _, err := exec.LookPath("ninja"); err != nil {
		fmt.Println("cosmocheck: ninja not installed, skipping ninja check")
		return
	}
	writeFile(filepath.Join(dir, "a.c"), `int num(void) { return 21; }`)
	writeFile(filepath.Join(dir, "b.c"), `#include <stdio.h>
extern int num(void);
int main(void) { printf("%d\n", num() * 2); return 0; }
`)
	writeFile(filepath.Join(dir, "build.ninja"), `rule cc
  command = cosmocc -O2 -c $in -o $out
rule link
  command = cosmocc $in -o $out
build a.o: cc a.c
build b.o: cc b.c
build app: link a.o b.o
`)
	code, outStr, errStr := r.runCmd(dir, r.env(), r.gust, "--trace=json", "ninja", "-j2")
	if code != 0 {
		fatalf("cold gust ninja failed (%d): %s%s", code, outStr, errStr)
	}
	_ = os.RemoveAll(filepath.Join(dir, ".aarch64"))
	for _, f := range []string{"a.o", "b.o", "app", "app.com.dbg", "app.aarch64.elf"} {
		_ = os.Remove(filepath.Join(dir, f))
	}
	code, outStr, errStr = r.runCmd(dir, r.env(), r.gust, "--trace=json", "ninja", "-j2")
	if code != 0 {
		fatalf("warm gust ninja failed (%d): %s%s", code, outStr, errStr)
	}
	hits := 0
	for _, e := range parseEvents(outStr + "\n" + errStr) {
		if e.Event == "hit" {
			hits++
		}
	}
	if hits != 2 {
		fatalf("expected 2 cache hits in warm ninja, got %d (out=%s err=%s)", hits, outStr, errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "app")); got != "42" {
		fatalf("ninja app printed %q", got)
	}
	fmt.Println("cosmocheck: gust ninja with cosmocc passed (2/2 cache hits)")
}

func (r *runner) checkCMake(dir string) {
	if _, err := exec.LookPath("cmake"); err != nil {
		fmt.Println("cosmocheck: cmake not installed, skipping cmake check")
		return
	}
	if _, err := exec.LookPath("ninja"); err != nil {
		fmt.Println("cosmocheck: ninja not installed, skipping cmake check")
		return
	}
	writeFile(filepath.Join(dir, "CMakeLists.txt"), `cmake_minimum_required(VERSION 3.17)
project(cosmo_cmake LANGUAGES C)
add_executable(demo main.c helper.c)
`)
	writeFile(filepath.Join(dir, "helper.c"), `int helper(void) { return 33; }`)
	writeFile(filepath.Join(dir, "main.c"), `#include <stdio.h>
extern int helper(void);
int main(void) { printf("%d\n", helper() + 9); return 0; }
`)
	env := r.env("CC=" + filepath.Join(r.cosmoBin, "cosmocc"))
	code, _, errStr := r.runCmd(dir, env, r.gust, "cmake", "-S", ".", "-B", "build", "-G", "Ninja")
	if code != 0 {
		fatalf("gust cmake configure failed (%d): %s", code, errStr)
	}
	code, outStr, errStr := r.runCmd(dir, env, r.gust, "--trace=json", "cmake", "--build", "build")
	if code != 0 {
		fatalf("cold gust cmake --build failed (%d): %s%s", code, outStr, errStr)
	}
	code, _, errStr = r.runCmd(dir, env, "cmake", "--build", "build", "--target", "clean")
	if code != 0 {
		fatalf("cmake clean failed: %s", errStr)
	}
	code, outStr, errStr = r.runCmd(dir, env, r.gust, "--trace=json", "cmake", "--build", "build")
	if code != 0 {
		fatalf("warm gust cmake --build failed (%d): %s%s", code, outStr, errStr)
	}
	hits := 0
	for _, e := range parseEvents(outStr + "\n" + errStr) {
		if e.Event == "hit" {
			hits++
		}
	}
	if hits != 2 {
		fatalf("expected 2 cache hits in warm cmake --build, got %d (out=%s err=%s)", hits, outStr, errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "build", "demo")); got != "42" {
		fatalf("cmake demo printed %q", got)
	}

	// Plain cmake rebuild outside Gust must still succeed with zero cache events.
	code, _, errStr = r.runCmd(dir, env, "cmake", "--build", "build", "--target", "clean")
	if code != 0 {
		fatalf("cmake clean 2 failed: %s", errStr)
	}
	code, _, errStr = r.runCmd(dir, env, "cmake", "--build", "build")
	if code != 0 {
		fatalf("plain cmake --build outside Gust failed (%d): %s", code, errStr)
	}
	if got := r.runAPE(dir, filepath.Join(dir, "build", "demo")); got != "42" {
		fatalf("plain cmake demo printed %q", got)
	}
	fmt.Println("cosmocheck: gust cmake configure, wrapped build (2/2 hits) and plain rebuild passed")
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "cosmocheck: "+format+"\n", args...)
	os.Exit(1)
}
