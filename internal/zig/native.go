package zig

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

//go:embed native_linux.zig
var compactNativeSource []byte

const compactNative = runtime.GOOS == "linux" && runtime.GOARCH == "amd64"

// Start CPU probe in parallel for native zig binaries; launcher scripts wait for zig env.
func discover(ctx context.Context, exe, path, key, cache string, ready func(Tool)) (Tool, error) {
	if tool, ok := recallTool(cache, key, path); ok {
		if ready != nil {
			ready(tool)
		}
		return tool, nil
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var work sync.WaitGroup
	var probe nativeResult
	if path != "" {
		work.Go(func() { probe = runNative(child, path, cache, os.Environ(), compactNative) })
	}
	tool, err := environment(ctx, exe)
	if err != nil || path != tool.Exe {
		cancel()
	}
	if err == nil && ready != nil {
		ready(tool)
	}
	work.Wait()
	if err != nil {
		return Tool{}, err
	}
	if path == tool.Exe && probe.err == nil {
		if tool, err = probe.resolve(tool); err == nil {
			rememberTool(cache, key, tool)
		}
		return tool, err
	}
	return tool.nativeTarget(ctx, cache)
}

// Restrict early probe to ELF/Mach-O binaries named zig without relative overrides;
// discard if zig env resolves a different binary.
func directCompiler(exe string) string {
	for _, name := range []string{"ZIG_LIB_DIR", "ZIG_GLOBAL_CACHE_DIR"} {
		if v := os.Getenv(name); v != "" && !filepath.IsAbs(v) {
			return ""
		}
	}
	path, err := exec.LookPath(exe)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil || filepath.Base(path) != "zig" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	var head [4]byte
	if _, err := io.ReadFull(file, head[:]); err != nil {
		return ""
	}
	switch string(head[:]) {
	case "\x7fELF", "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe":
		return path
	}
	return ""
}

type nativeResult struct {
	output []byte
	err    error
}

func (t Tool) nativeTarget(ctx context.Context, cache string) (Tool, error) {
	env := append(os.Environ(), "ZIG_LIB_DIR="+t.Lib, "ZIG_GLOBAL_CACHE_DIR="+t.Global)
	// This also handles a failed early query, e.g. a compiler without LLVM.
	return runNative(ctx, t.Exe, cache, env, false).resolve(t)
}

// Ask the selected compiler for its actual CPU features. Zig
// serializes both additions and subtractions relative to the model.
func runNative(ctx context.Context, exe, cache string, env []string, compact bool) nativeResult {
	if err := ctx.Err(); err != nil {
		return nativeResult{err: err}
	}
	source := nativeSource
	if compact {
		source = compactNativeSource
	}
	src, err := writeSource(cache, "native.zig", source)
	if err != nil {
		return nativeResult{err: err}
	}
	cmd := exec.CommandContext(ctx, exe, "run", src)
	if compact {
		cmd.Args = append(cmd.Args, "-OReleaseSmall", "-fno-compiler-rt")
	}
	cmd.Dir = filepath.Dir(src)
	cmd.Env = append(env, "ZIG_VERBOSE_CMD=", "ZIG_DEBUG_CMD=")
	out, err := cmd.CombinedOutput()
	return nativeResult{out, err}
}

func (r nativeResult) resolve(t Tool) (Tool, error) {
	if r.err != nil {
		return t, fmt.Errorf("native target query: %w", r.err)
	}
	lines := strings.Split(strings.TrimSpace(string(r.output)), "\n")
	if len(lines) < 2 || lines[len(lines)-2] != t.Target {
		return t, errors.New("cannot determine native target")
	}
	t.CPU = lines[len(lines)-1]
	return t, nil
}
