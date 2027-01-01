package cppcompile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/store"
)

// IsFilC selects candidates only. The shared driver names also need the
// distribution's layout. Compiler admission checks the executable digest.
func IsFilC(exe string) bool {
	switch filepath.Base(exe) {
	case "filcc", "fil++":
		return true
	case "clang", "clang++":
		if root, ok := strings.CutSuffix(filepath.Dir(exe), "/build/bin"); ok {
			_, err := os.Stat(filepath.Join(root, "pizfix", "lib", "filc_crt.o"))
			return err == nil
		}
	}
	return false
}

// The 0.687 Linux x86-64 musl package has four driver symlinks to one
// integrated frontend. Other distributions may produce additional outputs.
const filcDigest = "91e8ce73db31829cabf8aeb86259edf747a2ca1c03e09f78ef1eb80ca018392c"

func (b Bundle) filcLayout() bool {
	dir := filepath.Dir(b.Exe)
	return b.Clang && b.Assembler == "" && b.Objcopy == "" && absolute(b.Exe) &&
		strings.HasSuffix(dir, "/build/bin") && dir != "/build/bin" &&
		slices.Contains([]string{"filcc", "fil++", "clang", "clang++"}, filepath.Base(b.Exe)) &&
		b.Frontend == filepath.Join(dir, "clang-20")
}

// The ABI runtime is part of the tool identity. It must never be searched
// for the host libraries used to run the compiler itself.
func (b Bundle) filcRuntime() []string {
	dir := filepath.Join(filepath.Dir(b.Exe), "../../pizfix/lib")
	files := []string{"filc_crt.o", "libpizlo.so", "libc.so", "libyoloc.so", "libc++.so.1.0", "libc++abi.so.1.0"}
	for i, name := range files {
		files[i] = filepath.Join(dir, name)
	}
	return files
}

func (t *Tool) inspectFilC(ctx context.Context) (*Tool, error) {
	t.Clang, t.FilC = true, true
	real, err := filepath.EvalSymlinks(t.Exe)
	t.Frontend = real
	if err != nil || !t.filcLayout() {
		return nil, errors.New("unverified Fil-C driver layout")
	}
	// Pin before asking ldd to inspect a compiler outside the system tree.
	for _, path := range append([]string{real}, t.filcRuntime()...) {
		resolved, err := filepath.EvalSymlinks(path)
		info, statErr := os.Stat(path)
		if err != nil || resolved != path || statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, errors.New("unverified Fil-C toolchain file")
		}
		f, err := store.Describe(path, path[1:])
		if err != nil || path == real && (f.Hash != filcDigest || !f.Exec) {
			return nil, errors.New("expected Fil-C 0.687 Linux x86-64 musl toolchain")
		}
		t.state[path] = info
		t.Files = append(t.Files, f)
	}
	t.state[t.Exe] = t.state[real]
	return t.inspectPrograms(ctx)
}

func (p Invocation) checkFilC(args []string) error {
	if p.target != "" || p.Language != "c" && p.Language != "c++" || p.Dwo != "" {
		return errors.New("Fil-C requires a native C or C++ object")
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-flto") || strings.HasPrefix(arg, "--sysroot") || strings.HasPrefix(arg, "-isysroot") {
			return errors.New("Fil-C LTO and custom sysroots stay local")
		}
	}
	return p.checkClang(args)
}
