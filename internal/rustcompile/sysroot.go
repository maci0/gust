package rustcompile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"gust/internal/compiler"
	"gust/internal/store"
)

// Setup chooses a subset for this stream. The complete Bundle still identifies
// the compiler and each crate retains its own exact input manifest.
type Setup struct {
	Bundle
	Preload []store.File
}

func (b Bundle) Setup(inputs []store.File) Setup {
	setup := Setup{Bundle: b}
	dir := b.StdDir()
	for _, f := range inputs {
		if filepath.Dir("/"+f.Path) == dir && slices.Contains(b.Standard, f) && !slices.Contains(b.Files, f) {
			setup.Preload = append(setup.Preload, f)
		}
	}
	return setup
}

func (s Setup) Check() error {
	if len(s.Preload) != 0 && (store.Validate(s.Preload) != nil || !slices.Equal(s.Preload, s.Bundle.Setup(s.Preload).Preload)) {
		return errors.New("invalid Rust sysroot selection")
	}
	return s.Bundle.Check()
}

type mountedSysroot struct {
	dir   string
	files []store.File
	state map[string]fs.FileInfo
}

// StageSysroot verifies once into a private directory owned by the stream.
func (t *Tool) StageSysroot(s *store.Store, root string, files []store.File) error {
	if len(files) == 0 {
		return nil
	}
	if err := s.Stage(files, root); err != nil {
		return err
	}
	m := &mountedSysroot{dir: filepath.Join(root, t.StdDir()), files: files, state: make(map[string]fs.FileInfo)}
	for _, path := range sysrootPaths(m.dir, files) {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		m.state[path] = info
	}
	t.sysroot = m
	return nil
}

func sysrootPaths(dir string, files []store.File) []string {
	paths := []string{dir}
	for _, f := range files {
		paths = append(paths, filepath.Join(dir, filepath.Base(f.Path)))
	}
	return paths
}

// Inputs excludes an exact, unchanged sysroot from per-crate transfer and
// staging. Even a strict subset needs its own tree to preserve crate lookup.
func (t Tool) Inputs(files []store.File) []store.File {
	m := t.sysroot
	if m == nil {
		return files
	}
	dir := t.StdDir()
	var rest []store.File
	n := 0
	for _, f := range files {
		if !below("/"+f.Path, dir) {
			rest = append(rest, f)
		} else if n == len(m.files) || f != m.files[n] {
			return files
		} else {
			n++
		}
	}
	if n != len(m.files) {
		return files
	}
	for path, before := range m.state {
		if now, err := os.Lstat(path); err != nil || !compiler.SameFile(before, now) {
			return files
		}
	}
	return rest
}

// Some distributions install rustc_driver beside the standard libraries.
// Mounting the entire directory would hide its runtime alias.
func (m *mountedSysroot) mounts(root string) ([]string, error) {
	var args []string
	for _, f := range m.files {
		dest := filepath.Join(root, f.Path)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dest, nil, 0600); err != nil {
			return nil, err
		}
		args = append(args, "--ro-bind", filepath.Join(m.dir, filepath.Base(f.Path)), "/"+f.Path)
	}
	return args, nil
}
