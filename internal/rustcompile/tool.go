package rustcompile

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gust/internal/store"
)

const Version = "1.101.0"

type Tool struct {
	Exe, Root, ID, Interpreter string
}

// Inspect fingerprints the official compiler, its shared objects and the
// complete native standard library. The worker uses its own installation.
func Inspect(ctx context.Context, compiler string) (Tool, error) {
	var t Tool
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || !filepath.IsAbs(compiler) || filepath.Base(compiler) != "rustc" {
		return t, errors.New("unsupported Rust compiler host")
	}
	exe, err := filepath.EvalSymlinks(compiler)
	if err != nil || exe != compiler {
		return t, errors.New("Rust compiler uses an indirection")
	}
	cmd := exec.CommandContext(ctx, exe, "-vV")
	cmd.Env = []string{"LC_ALL=C"}
	v, err := cmd.Output()
	if err != nil || !slices.Contains(strings.Split(string(v), "\n"), "host: "+Host) ||
		!slices.Contains(strings.Split(string(v), "\n"), "release: "+Version) ||
		!slices.Contains(strings.Split(string(v), "\n"), "commit-hash: 4fe83d837d4fb63f0c49e9bf5c74ea07cb8ced25") {
		return t, errors.New("unsupported Rust compiler release")
	}
	t.Exe = exe
	t.Root = filepath.Dir(filepath.Dir(exe))
	var files []store.File
	add := func(path string) error {
		name, err := filepath.Rel(t.Root, path)
		if err != nil {
			return err
		}
		f, err := store.Describe(path, name)
		if err == nil {
			files = append(files, f)
		}
		return err
	}
	if err := add(exe); err != nil {
		return t, err
	}
	lib := filepath.Join(t.Root, "lib")
	entries, err := os.ReadDir(lib)
	if err != nil {
		return t, err
	}
	for _, d := range entries {
		if !d.IsDir() {
			if !d.Type().IsRegular() {
				return t, errors.New("unexpected Rust compiler library")
			}
			if err := add(filepath.Join(lib, d.Name())); err != nil {
				return t, err
			}
		}
	}
	std := filepath.Join(lib, "rustlib", Host, "lib")
	if err := filepath.WalkDir(std, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return errors.New("unexpected Rust standard library file")
		}
		return add(path)
	}); err != nil {
		return t, err
	}
	interp, err := interpreter(exe)
	if err != nil {
		return t, err
	}
	t.Interpreter = interp
	data, err := json.Marshal(files)
	if err != nil {
		return t, err
	}
	t.ID = store.Sum(data)
	return t, nil
}

func interpreter(path string) (string, error) {
	f, err := elf.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			b, err := io.ReadAll(io.LimitReader(p.Open(), 4096))
			return strings.TrimRight(string(b), "\x00"), err
		}
	}
	return "", errors.New("missing Rust ELF interpreter")
}

// libraries reports only the compiler's platform runtime libraries. The
// toolchain's own libraries are verified by Inspect and never uploaded.
func (t Tool) libraries(ctx context.Context, env []string) ([]Library, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/ldd", t.Exe)
	cmd.Env = []string{"LC_ALL=C"}
	for _, item := range env {
		name, _, _ := strings.Cut(item, "=")
		switch {
		case name == "LD_LIBRARY_PATH":
			cmd.Env = append(cmd.Env, item)
		case strings.HasPrefix(name, "LD_"), name == "GLIBC_TUNABLES", name == "RUSTC_BOOTSTRAP",
			name == "RUSTC_LOG", name == "RUSTC_FORCE_INCREMENTAL", name == "LLVM_PROFILE_FILE",
			name == "RUSTFLAGS_BOOTSTRAP", name == "RUSTC_OVERRIDE_VERSION_STRING":
			return nil, errors.New("compiler runtime environment override")
		}
	}
	if _, err := os.Stat("/etc/ld.so.preload"); !os.IsNotExist(err) {
		return nil, errors.New("system dynamic loader preload")
	}
	data, err := cmd.Output()
	if err != nil {
		return nil, errors.New("could not resolve Rust compiler runtime")
	}
	var libs []Library
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "linux-vdso.so.1" {
			continue
		}
		path := fields[0]
		if len(fields) == 4 && fields[1] == "=>" {
			path = fields[2]
		} else if len(fields) != 2 || !filepath.IsAbs(path) {
			return nil, errors.New("unrecognized Rust runtime dependency")
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		if below(real, t.Root) {
			continue
		}
		name := filepath.Base(fields[0])
		if !systemLibrary(name) || !systemPath(real) || !runtimeFile(name, real) {
			return nil, errors.New("unverified Rust runtime library")
		}
		libs = append(libs, Library{Name: name, Path: real})
	}
	slices.SortFunc(libs, func(a, b Library) int { return strings.Compare(a.Name, b.Name) })
	return libs, nil
}
