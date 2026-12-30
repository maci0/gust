// Package rustcompile plans and verifies Rust compiler actions.
package rustcompile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gust/internal/store"
)

const Host = "x86_64-unknown-linux-gnu"

type Invocation struct {
	Args                 []string
	Name, Source, OutDir string
	suffix               string
	emit                 int
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
var suffix = regexp.MustCompile(`^-[a-f0-9]+$`)

func absolute(path string) bool {
	return filepath.IsAbs(path) && path != "/" && filepath.Clean(path) == path &&
		!strings.ContainsAny(path, " \\:\t\r\n\x00")
}

func below(path, dir string) bool {
	return strings.HasPrefix(path, dir+"/")
}

func sandboxPath(path string) bool {
	if !absolute(path) {
		return false
	}
	for _, reserved := range []string{"/dev", "/proc", "/gust-runtime"} {
		if path == reserved || below(path, reserved) {
			return false
		}
	}
	return true
}

// Parse accepts Cargo's non-incremental leaf library invocations. Reject
// unknown options so a new flag cannot silently add an undeclared input.
func Parse(args []string) (Invocation, error) {
	p := Invocation{Args: args, emit: -1}
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		switch key {
		case "--print", "-vV", "-V", "--version", "--help":
			return p, errors.New("compiler query")
		}
	}
	// Build script and proc-macro paths can be relative. Classify these
	// before interpreting any of their other arguments.
	for i := 0; i < len(args); i++ {
		key, value, inline := strings.Cut(args[i], "=")
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		switch {
		case key == "--crate-name":
			p.Name = value
		case key == "--crate-type" && value == "proc-macro":
			return p, errors.New("procedural macro")
		}
	}
	if p.Name == "build_script_build" {
		return p, errors.New("build script")
	}
	var library, jsonErrors, artifacts bool
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		key, value, inline := strings.Cut(arg, "=")
		switch key {
		case "-":
			return p, errors.New("compiler query")
		case "--crate-name", "--crate-type", "--edition", "--out-dir", "--emit", "--error-format", "--json",
			"--cfg", "--check-cfg", "--cap-lints", "--force-warn", "-C", "-L", "--extern":
			if !inline {
				i++
				if i == len(args) {
					return p, errors.New("incomplete compiler argument")
				}
				value = args[i]
			}
		default:
			if !absolute(arg) || !strings.HasSuffix(arg, ".rs") || p.Source != "" {
				return p, errors.New("unsupported compiler option")
			}
			p.Source = arg
			continue
		}
		switch key {
		case "--crate-name":
			p.Name = value
		case "--crate-type":
			library = value == "lib" || value == "rlib"
		case "--edition":
			if !slices.Contains([]string{"2015", "2018", "2021", "2024"}, value) {
				return p, errors.New("unsupported edition")
			}
		case "--out-dir":
			p.OutDir = value
		case "--emit":
			if !inline || value != "dep-info,metadata,link" {
				return p, errors.New("unsupported emission")
			}
			p.emit = i
		case "--error-format":
			jsonErrors = value == "json"
		case "--json":
			artifacts = slices.Contains(strings.Split(value, ","), "artifacts")
		case "--extern":
			return p, errors.New("external crate")
		case "-L":
			return p, errors.New("library search path")
		case "-C":
			option, value, _ := strings.Cut(value, "=")
			switch option {
			case "extra-filename":
				p.suffix = value
			case "metadata", "opt-level", "panic", "embed-bitcode", "strip", "debuginfo",
				"debug-assertions", "overflow-checks", "codegen-units":
			default:
				return p, errors.New("unsupported code generation option")
			}
			key += option
		case "--cfg", "--check-cfg", "--force-warn":
			continue
		}
		if seen[key] {
			return p, errors.New("repeated compiler option")
		}
		seen[key] = true
	}
	if !library {
		return p, errors.New("linking or unsupported crate type")
	}
	if !identifier.MatchString(p.Name) || p.Source == "" || !absolute(p.OutDir) || p.emit < 0 ||
		!jsonErrors || !artifacts || !suffix.MatchString(p.suffix) {
		return p, errors.New("unsupported Cargo compiler invocation")
	}
	return p, nil
}

type Variable struct {
	Name  string
	Value *string
}

type Library struct {
	Name, Path string
}

type Action struct {
	ToolID, Dir, Compiler, Interpreter string
	Args                               []string
	Files                              []store.File
	Libraries                          []Library
	Env                                []Variable
}

func (a Action) Key() string {
	b, _ := json.Marshal(a)
	return store.Sum(append([]byte("gust-rust-leaf-v1\x00"), b...))
}

// Validate is also called by the worker before staging any data.
func (a Action) Validate() (Invocation, error) {
	p, err := Parse(a.Args)
	if err != nil {
		return p, err
	}
	root := filepath.Dir(filepath.Dir(a.Compiler))
	if !sandboxPath(a.Dir) || !sandboxPath(root) || !strings.HasSuffix(a.Compiler, "/bin/rustc") ||
		!sandboxPath(p.OutDir) || !below(p.Source, a.Dir) || below(a.Dir, p.OutDir) || a.Dir == p.OutDir ||
		below(a.Dir, root) || below(root, a.Dir) || below(p.OutDir, root) || below(root, p.OutDir) ||
		a.Dir == root || p.OutDir == root ||
		!slices.Contains([]string{"/lib64/ld-linux-x86-64.so.2", "/lib/ld-linux-x86-64.so.2"}, a.Interpreter) ||
		!store.ValidHash(a.ToolID) || store.Validate(a.Files) != nil {
		return p, errors.New("invalid Rust action")
	}
	libs := map[string]bool{}
	names := map[string]bool{}
	for _, lib := range a.Libraries {
		if !absolute(lib.Path) || !runtimeFile(lib.Name, lib.Path) || names[lib.Name] ||
			!systemLibrary(lib.Name) || !systemPath(lib.Path) {
			return p, errors.New("invalid Rust runtime library")
		}
		libs[lib.Path], names[lib.Name] = true, true
	}
	if !names["ld-linux-x86-64.so.2"] {
		return p, errors.New("missing Rust runtime loader")
	}
	var source bool
	for _, f := range a.Files {
		path := "/" + f.Path
		if path == p.Source {
			source = true
		}
		if libs[path] {
			delete(libs, path)
		} else if !absolute(path) || !below(path, a.Dir) || !strings.HasSuffix(path, ".rs") || below(path, p.OutDir) {
			return p, errors.New("undeclared Rust input path")
		}
	}
	if !source || len(libs) != 0 {
		return p, errors.New("missing Rust action inputs")
	}
	last := ""
	for _, v := range a.Env {
		if !identifier.MatchString(v.Name) || v.Name <= last || !shareVariable(v, a.Dir) {
			return p, errors.New("invalid Rust compile-time environment")
		}
		last = v.Name
	}
	return p, nil
}

func systemLibrary(name string) bool {
	return slices.Contains([]string{"ld-linux-x86-64.so.2", "libc.so.6", "libdl.so.2", "libgcc_s.so.1",
		"libm.so.6", "libpthread.so.0", "librt.so.1", "libz.so.1"}, name)
}

func runtimeFile(name, path string) bool {
	base := filepath.Base(path)
	return base == name || strings.HasPrefix(base, name+".")
}

func systemPath(path string) bool {
	return below(path, "/usr/lib") || below(path, "/usr/lib64") || below(path, "/lib") || below(path, "/lib64")
}

var publicValue = regexp.MustCompile(`^[a-zA-Z0-9_.+-]{0,128}$`)
var revision = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func shareVariable(v Variable, dir string) bool {
	if v.Value == nil {
		return v.Name != "LD_LIBRARY_PATH"
	}
	switch v.Name {
	case "CARGO_MANIFEST_DIR":
		return *v.Value == dir
	case "CARGO_CRATE_NAME", "CARGO_PKG_NAME", "CARGO_PKG_VERSION", "CARGO_PKG_VERSION_MAJOR",
		"CARGO_PKG_VERSION_MINOR", "CARGO_PKG_VERSION_PATCH", "CARGO_PKG_VERSION_PRE":
		return publicValue.MatchString(*v.Value)
	case "GITHUB_SHA":
		return revision.MatchString(*v.Value)
	}
	return false
}

func (p Invocation) outputNames() []string {
	return []string{p.Name + p.suffix + ".d", "lib" + p.Name + p.suffix + ".rlib", "lib" + p.Name + p.suffix + ".rmeta"}
}

type Reply struct {
	Stdout, Stderr []byte
}

func (a Action) CheckResult(result store.Result) (Reply, error) {
	p, err := a.Validate()
	if err != nil {
		return Reply{}, err
	}
	var reply Reply
	if err := json.Unmarshal(result.Reply, &reply); err != nil {
		return reply, err
	}
	if err := store.Validate(result.Files); err != nil {
		return reply, err
	}
	names := p.outputNames()
	for _, f := range result.Files {
		if !fs.ValidPath(f.Path) || !slices.Contains(names, f.Path) || f.Exec || f.Size == 0 {
			return reply, errors.New("unexpected Rust output")
		}
	}
	if len(result.Files) != len(names) {
		return reply, errors.New("missing Rust outputs")
	}
	return reply, nil
}
