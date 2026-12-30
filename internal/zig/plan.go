package zig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"gust/internal/store"
)

// Action is the portable part of a compile. Only this data travels to a worker.
// Every argument containing a machine-local directory is handled separately.
type Action struct {
	ToolID  string
	Version string
	Args    []string
	Files   []store.File
}

func (a Action) Key() string {
	data, _ := json.Marshal(a)
	return store.Sum(append([]byte("gust-zig-v2\x00"), data...))
}

type Plan struct {
	Action
	Dir, Cache, Name string
	Listen           bool
	Output           string
	Run              bool
	RunArgs          []string
}

func abs(dir, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(dir, name)
}

func PlanCompile(t Tool, id, dir string, args []string, listen bool) (Plan, error) {
	p := Plan{Action: Action{ToolID: id, Version: t.Version}, Dir: dir, Listen: listen}
	if len(args) == 0 || !(IsCompile(args) || args[0] == "run") {
		return p, errors.New("not a compile")
	}
	for _, k := range []string{"ZIG_LIBC", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "NIX_CFLAGS_COMPILE", "NIX_CFLAGS_LINK", "NIX_LDFLAGS"} {
		if os.Getenv(k) != "" {
			return p, fmt.Errorf("local toolchain environment %s", k)
		}
	}
	if !listen && args[0] == "test-obj" {
		return p, errors.New("test-obj requires native test options")
	}
	args = slices.Clone(args)
	if listen {
		if args[len(args)-1] != "--listen=-" {
			return p, errors.New("not a one-shot compile")
		}
		args = args[:len(args)-1]
	} else if args[0] == "run" {
		p.Run = true
		if idx := slices.Index(args, "--"); idx >= 0 {
			p.RunArgs = args[idx+1:]
			args = args[:idx]
		}
		args[0] = "build-exe"
	} else if args[0] == "test" {
		p.Run = true
	}
	p.Cache = os.Getenv("ZIG_LOCAL_CACHE_DIR")
	if p.Cache == "" {
		p.Cache = ".zig-cache"
	}
	src := newSources(dir)
	p.Args = []string{args[0]}
	hasTarget, hasCPU, hasModule := false, false, false
	addTarget := func() {
		if !hasTarget {
			p.Args = append(p.Args, "-target", t.Target)
			if !hasCPU {
				p.Args = append(p.Args, "-mcpu", t.CPU)
			}
		}
	}
	global, lib := t.Global, t.Lib
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if !utf8.ValidString(arg) {
			return p, errors.New("non-UTF-8 argument")
		}
		switch arg {
		case "--cache-dir", "--global-cache-dir", "--zig-lib-dir", "--build-root", "--name", "--dep", "-O", "-target", "-mcpu", "--test-filter", "--test-runner", "--error-limit", "--color", "--version", "-mcmodel", "--subsystem", "--entry", "--export", "--stack", "--image-base", "--section-start":
			i++
			if i == len(args) {
				return p, fmt.Errorf("missing value for %s", arg)
			}
			val := args[i]
			if !utf8.ValidString(val) {
				return p, errors.New("non-UTF-8 option")
			}
			switch arg {
			case "--cache-dir":
				p.Cache = val
				continue
			case "--global-cache-dir":
				global = abs(dir, val)
				continue
			case "--zig-lib-dir":
				lib = abs(dir, val)
				continue
			case "--build-root":
				if abs(dir, val) != dir {
					return p, errors.New("separate build root")
				}
				continue
			case "--name":
				if val == "configurer" {
					return p, errors.New("project configurer")
				}
				if !safePath(val) || strings.Contains(val, "/") {
					return p, errors.New("invalid output name")
				}
				p.Name = val
			case "-target":
				if val == "native" {
					val = t.Target
					if !hasCPU {
						p.Args = append(p.Args, "-mcpu", t.CPU)
						hasCPU = true
					}
				}
				if strings.Contains(val, "native") {
					return p, errors.New("partially native target")
				}
				hasTarget = true
			case "-mcpu":
				if val == "native" {
					val = t.CPU
				} else if strings.HasPrefix(val, "native") {
					return p, errors.New("relative native CPU features")
				}
				hasCPU = true
			case "--test-runner":
				path, err := src.local(val)
				if err != nil {
					return p, err
				}
				if err := src.add(path, true); err != nil {
					return p, err
				}
				val = path
			}
			if strings.ContainsAny(val, "/\\") && arg != "--test-runner" {
				return p, errors.New("path in compiler flag")
			}
			p.Args = append(p.Args, arg, val)
			continue
		case "--test-no-exec":
			if args[0] != "test" {
				return p, errors.New("unexpected test option")
			}
			p.Run = false
			continue
		case "-femit-bin":
			continue
		}
		switch {
		case strings.HasPrefix(arg, "-M"):
			name, path, ok := strings.Cut(arg, "=")
			if !ok || path == "" || !strings.HasSuffix(path, ".zig") || strings.ContainsAny(name, "/\\") {
				return p, errors.New("non-Zig module")
			}
			local, err := src.local(path)
			if err != nil {
				return p, err
			}
			if err := src.add(local, true); err != nil {
				return p, err
			}
			if p.Name == "" {
				p.Name = strings.TrimPrefix(name, "-M")
			}
			addTarget()
			hasModule, hasTarget, hasCPU = true, false, false
			p.Args = append(p.Args, name+"="+local)
		case strings.HasPrefix(arg, "-femit-bin=") && !listen:
			if p.Output != "" || len(arg) == len("-femit-bin=") {
				return p, errors.New("invalid output option")
			}
			p.Output = strings.TrimPrefix(arg, "-femit-bin=")
		case !strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, ".zig"):
			path, err := src.local(arg)
			if err != nil {
				return p, err
			}
			if err := src.add(path, true); err != nil {
				return p, err
			}
			if p.Name == "" {
				p.Name = baseName(path)
			}
			p.Args = append(p.Args, path)
		case strings.HasPrefix(arg, "-mcpu="):
			cpu := strings.TrimPrefix(arg, "-mcpu=")
			if cpu == "native" {
				cpu = t.CPU
			} else if strings.HasPrefix(cpu, "native") {
				return p, errors.New("relative native CPU features")
			}
			if strings.ContainsAny(cpu, "/\\") {
				return p, errors.New("invalid CPU")
			}
			p.Args = append(p.Args, "-mcpu", cpu)
			hasCPU = true
		case portableFlag(arg):
			p.Args = append(p.Args, arg)
		default:
			return p, fmt.Errorf("unsupported argument %q", arg)
		}
	}
	if global != t.Global || lib != t.Lib {
		return p, errors.New("custom toolchain directories")
	}
	if !hasModule {
		addTarget()
	}
	if p.Name == "" {
		return p, errors.New("missing Zig source")
	}
	p.Cache = abs(dir, p.Cache)
	var err error
	p.Files, err = src.manifest()
	p.prepareOutput()
	return p, err
}

func baseName(s string) string { return strings.TrimSuffix(filepath.Base(s), ".zig") }

func portableFlag(arg string) bool {
	if strings.ContainsAny(arg, "/\\") {
		return false
	}
	switch arg {
	case "-fincremental", "-fno-emit-bin", "-ffuzz", "-femit-docs", "-femit-asm", "-femit-llvm-ir", "-femit-llvm-bc", "-femit-h", "--build-id=uuid":
		return false
	case "-dynamic", "-static", "-shared", "-rdynamic", "-pie", "-no-pie", "-r", "-s", "--gc-sections", "--no-gc-sections", "--export-dynamic", "--no-entry", "--import-memory", "--export-memory", "--import-table", "--export-table", "--shared-memory", "--no-gc-sections-for-debug":
		return true
	}
	for _, p := range []string{"-O", "-f", "-g", "-m", "-ofmt=", "-j", "--build-id", "--compress-debug-sections=", "--initial-memory=", "--max-memory=", "--global-base=", "--export=", "--entry="} {
		if strings.HasPrefix(arg, p) && !strings.HasPrefix(arg, "-femit-") && !strings.HasPrefix(arg, "-fmodule") && !strings.HasPrefix(arg, "-mcpu") {
			return true
		}
	}
	return false
}

// CheckInputs requires that the staged manifest cover every project file Zig
// says it actually read. The global cache may also hold generated builtins.
func (a Action) CheckInputs(r Report, dir, cache string) error {
	known := make(map[string]bool, len(a.Files))
	for _, f := range a.Files {
		known[f.Path] = true
	}
	for _, input := range r.Inputs {
		path := input[1:]
		switch input[0] {
		case 2:
			if !inToolchain(path) {
				return fmt.Errorf("unverified Zig library input %q", path)
			}
			continue
		case 3:
			path = abs(cache, path)
		case 4:
			if strings.HasPrefix(path, "b/") && strings.HasSuffix(path, "/builtin.zig") {
				continue
			}
			return fmt.Errorf("unstaged global input %q", path)
		}
		rel, err := filepath.Rel(dir, abs(dir, path))
		if err != nil || !known[filepath.ToSlash(rel)] {
			return fmt.Errorf("unstaged compiler input %q", path)
		}
	}
	if len(r.Inputs) == 0 {
		return errors.New("missing file input report")
	}
	return nil
}

// Primary selects the user-facing artifact. LLVM can retain intermediate
// objects such as app_zcu.o next to the requested file in the digest folder.
func (p Plan) Primary(files []store.File) (store.File, error) {
	name := p.Name
	var candidates []string
	switch p.Args[0] {
	case "test":
		if !slices.Contains(p.Args, "--name") {
			name = "test"
		}
		fallthrough
	case "build-exe":
		candidates = []string{name, name + ".exe", name + ".wasm", name + ".c"}
	case "build-obj", "test-obj":
		candidates = []string{name + ".o", name + ".obj", name + ".c"}
	case "build-lib":
		candidates = []string{"lib" + name + ".a", "lib" + name + ".so", "lib" + name + ".dylib", name + ".dll", name + ".lib", name + ".a", name + ".wasm"}
	}
	for _, want := range candidates {
		for _, f := range files {
			if f.Path == want && safePath(f.Path) && filepath.Base(f.Path) == f.Path {
				return f, nil
			}
		}
	}
	return store.File{}, errors.New("unrecognized primary output")
}
