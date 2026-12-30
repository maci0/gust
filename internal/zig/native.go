package zig

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Start independent probes together when the selected command is a native
// compiler. A launcher script can select a different Zig, so wait for its
// environment and use the compiler it reports instead.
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
		work.Go(func() { probe = runNative(child, path, cache, os.Environ()) })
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

// The private probe uses a different working directory. Relative overrides
// need zig env first. Restrict the early path to ELF and Mach-O executables
// named zig. Only use the result if zig env confirms the same executable.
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
	return runNative(ctx, t.Exe, cache, env).resolve(t)
}

// Ask the selected compiler for its actual CPU features. Zig
// serializes both additions and subtractions relative to the model.
func runNative(ctx context.Context, exe, cache string, env []string) nativeResult {
	if err := ctx.Err(); err != nil {
		return nativeResult{err: err}
	}
	src, err := writeSource(cache, "native.zig", nativeSource)
	if err != nil {
		return nativeResult{err: err}
	}
	cmd := exec.CommandContext(ctx, exe, "run", src)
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
