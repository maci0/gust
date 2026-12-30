package zig

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"gust/internal/store"
)

//go:embed native.zig
var nativeSource []byte

type Tool struct {
	Exe, Lib, Global, Version string
	Target, CPU               string
}

var zonField = regexp.MustCompile(`(?m)^    \.([a-z_]+) = ("(?:[^"\\]|\\.)*"),$`)
var versionPattern = regexp.MustCompile(`^0\.(16|17)\.[0-9]+$`)
var seedPattern = regexp.MustCompile(`^0x[0-9a-f]+$`)

func Discover(ctx context.Context, exe, cache string) (Tool, error) {
	tool, err := environment(ctx, exe)
	if err != nil {
		return Tool{}, err
	}
	return tool.nativeTarget(ctx, cache)
}

// Preflight overlaps independent checks after resolving the compiler.
// A nonempty shim also asks Zig to prepare its runner. Never start the build or
// distribute work until all three checks succeed.
func Preflight(ctx context.Context, exe, cache, shim string, args []string) (Tool, string, *exec.Cmd, error) {
	tool, err := environment(ctx, exe)
	if err != nil {
		return Tool{}, "", nil, err
	}
	var (
		work                      sync.WaitGroup
		id                        string
		runner                    *exec.Cmd
		fingerprintErr, runnerErr error
	)
	work.Go(func() { id, fingerprintErr = tool.Fingerprint(cache) })
	if shim != "" {
		work.Go(func() { runner, runnerErr = tool.Runner(ctx, shim, cache, args) })
	}
	resolved, targetErr := tool.nativeTarget(ctx, cache)
	work.Wait()
	if err := errors.Join(targetErr, fingerprintErr, runnerErr); err != nil {
		return Tool{}, "", nil, err
	}
	return resolved, id, runner, nil
}

func environment(ctx context.Context, exe string) (Tool, error) {
	var tool Tool
	out, err := exec.CommandContext(ctx, exe, "env").Output()
	if err != nil {
		return tool, err
	}
	fields := map[string]string{}
	for _, m := range zonField.FindAllSubmatch(out, -1) {
		val, err := strconv.Unquote(string(m[2]))
		if err != nil {
			return tool, err
		}
		fields[string(m[1])] = val
	}
	tool = Tool{Exe: fields["zig_exe"], Version: fields["version"]}
	if !versionPattern.MatchString(tool.Version) || !filepath.IsAbs(tool.Exe) || fields["lib_dir"] == "" || fields["global_cache_dir"] == "" {
		return tool, errors.New("unsupported zig env or compiler version")
	}
	// Zig 0.16 and 0.17 shorten paths inside the project, even for
	// absolute environment overrides. Resolve before any helper changes cwd.
	tool.Lib, err = filepath.Abs(fields["lib_dir"])
	if err != nil {
		return Tool{}, err
	}
	tool.Global, err = filepath.Abs(fields["global_cache_dir"])
	if err != nil {
		return Tool{}, err
	}
	tool.Target = fields["target"]
	return tool, nil
}

func (tool Tool) nativeTarget(ctx context.Context, cache string) (Tool, error) {
	// Use the matching Zig standard library to serialize all host CPU feature
	// additions and subtractions. A model name alone can miss disabled features.
	src, err := writeSource(cache, "native.zig", nativeSource)
	if err != nil {
		return tool, err
	}
	cmd := exec.CommandContext(ctx, tool.Exe, "run", src)
	cmd.Dir = filepath.Dir(src)
	cmd.Env = append(os.Environ(), "ZIG_VERBOSE_CMD=", "ZIG_DEBUG_CMD=",
		"ZIG_LIB_DIR="+tool.Lib, "ZIG_GLOBAL_CACHE_DIR="+tool.Global)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return tool, fmt.Errorf("native target query: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 || lines[len(lines)-2] != tool.Target {
		return tool, errors.New("cannot determine native target")
	}
	tool.Target, tool.CPU = lines[len(lines)-2], lines[len(lines)-1]
	return tool, nil
}

func writeSource(cache, name string, data []byte) (string, error) {
	path := filepath.Join(cache, "support", store.Sum(data), name)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return path, nil
	}
	return path, store.Atomic(path, 0600, func(w io.Writer) error { _, err := w.Write(data); return err })
}

func BuildSupported(args []string) bool {
	for _, s := range args {
		if s == "--" {
			break
		}
		switch strings.SplitN(s, "=", 2)[0] {
		case "--watch", "--webui", "--fuzz", "--listen", "--time-report", "-fincremental", "--build-runner", "--zig-lib", "--zig-lib-dir", "--help", "-h", "--list-steps", "-l", "--fetch", "--print-configuration", "--print-configuration-path":
			return false
		}
	}
	return os.Getenv("ZIG_BUILD_RUNNER") == ""
}

// Runner replaces only the compiler path used for child processes. The build
// graph, package manager, install steps and executed programs stay on the host.
func (t Tool) Runner(ctx context.Context, shim, cache string, args []string) (*exec.Cmd, error) {
	if strings.HasPrefix(t.Version, "0.16.") {
		// Zig 0.16 has a build-runner override. Patch a private copy of the
		// installed source, only if the exact expected assignment is present.
		data, err := os.ReadFile(filepath.Join(t.Lib, "compiler", "build_runner.zig"))
		if err != nil {
			return nil, err
		}
		needle := []byte(".zig_exe = zig_exe,")
		if bytes.Count(data, needle) != 1 {
			return nil, errors.New("unsupported Zig build runner")
		}
		replacement := []byte(".zig_exe = val: { _ = zig_exe; break :val " + strconv.Quote(shim) + "; },")
		path, err := writeSource(cache, "build_runner.zig", bytes.Replace(data, needle, replacement, 1))
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, t.Exe, append([]string{"build", "--build-runner", path}, args...)...), nil
	}

	// Ask Zig itself to locate or build the matching Maker. The deliberately
	// unknown option stops it before looking for a project or running build.zig.
	const probe = "--gust-find-maker"
	cmd := exec.CommandContext(ctx, t.Exe, "build", probe)
	cmd.Env = append(os.Environ(), "ZIG_VERBOSE_CMD=1")
	out, _ := cmd.CombinedOutput()
	maker, seed, err := t.makerLine(string(out))
	if err != nil {
		return nil, err
	}
	argv := []string{"build", "--zig-lib=" + t.Lib, "--zig=" + shim, "--global-cache=" + t.Global, "--seed=" + seed}
	return exec.CommandContext(ctx, maker, append(argv, args...)...), nil
}

func (t Tool) makerLine(out string) (string, string, error) {
	for line := range strings.SplitSeq(out, "\n") {
		line, ok := strings.CutPrefix(line, "info: ")
		if !ok {
			continue
		}
		// The probe uses the same cwd-relative spelling as zig env. Validate
		// all three resolved paths against the selected toolchain before use.
		maker, rest := makerArg(line)
		build, rest := makerArg(rest)
		libArg, rest := makerArg(rest)
		exeArg, rest := makerArg(rest)
		globalArg, rest := makerArg(rest)
		lib, foundLib := strings.CutPrefix(libArg, "--zig-lib=")
		global, foundGlobal := strings.CutPrefix(globalArg, "--global-cache=")
		if build != "build" || exeArg != "--zig="+t.Exe || !foundLib || !foundGlobal || maker == "" || lib == "" || global == "" {
			continue
		}
		maker, makerErr := filepath.Abs(maker)
		lib, libErr := filepath.Abs(lib)
		global, globalErr := filepath.Abs(global)
		if makerErr != nil || libErr != nil || globalErr != nil || lib != t.Lib || global != t.Global {
			continue
		}
		seedArg, _ := makerArg(rest)
		seed, ok := strings.CutPrefix(seedArg, "--seed=")
		dir := filepath.Dir(maker)
		if !ok || !seedPattern.MatchString(seed) || filepath.Base(maker) != "maker" || filepath.Dir(dir) != filepath.Join(t.Global, "o") || !digestDir(filepath.Base(dir)) {
			continue
		}
		return maker, seed, nil
	}
	return "", "", errors.New("cannot locate the matching Zig Maker")
}

// Zig quotes a whole argument when its value contains spaces. Only consume
// ordinary and double-quoted arguments, never evaluate shell syntax.
func makerArg(line string) (string, string) {
	if tail, quoted := strings.CutPrefix(line, `"`); quoted {
		arg, rest, ok := strings.Cut(tail, `" `)
		if !ok || strings.Contains(arg, `"`) {
			return "", ""
		}
		return arg, rest
	}
	arg, rest, _ := strings.Cut(line, " ")
	return arg, rest
}

func digestDir(name string) bool {
	return len(name) == 32 && strings.Trim(name, "0123456789abcdef") == ""
}

func IsCompile(args []string) bool {
	return len(args) > 0 && slices.Contains([]string{"build-exe", "build-lib", "build-obj", "test", "test-obj"}, args[0])
}

func SupportedVersion(version string) bool { return versionPattern.MatchString(version) }
