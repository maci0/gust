package zig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/store"
)

// Windows records the PDB basename inside the executable and the DLL name
// inside the import library. Keep the requested stem in the action key, even
// though the destination directory remains private to the caller. Preserve
// p.Name because Zig names the import library after the compilation unit.
func (p *Plan) prepareOutput() {
	if p.Listen || p.Output == "" {
		return
	}
	switch p.Args[0] {
	case "build-exe", "test":
	case "build-lib":
		if !slices.Contains(p.Args, "-dynamic") {
			return
		}
	default:
		return
	}
	i := slices.Index(p.Args, "-target")
	if i < 0 || i+1 >= len(p.Args) || !strings.Contains(p.Args[i+1], "-windows") {
		return
	}
	base := filepath.Base(p.Output)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if safePath(stem) && !strings.HasPrefix(stem, "-") {
		p.Args = append(p.Args, "--name", stem)
	}
}

// Publish returns the filename inside Zig's digest directory. Only direct
// invocations copy artifacts into the user's tree. A build graph lets Zig
// handle installation from the complete digest directory itself.
func (p Plan) Publish(s *store.Store, files []store.File) (string, error) {
	if err := store.Validate(files); err != nil {
		return "", err
	}
	original := p.Name
	if n := len(p.Args); n >= 2 && p.Args[n-2] == "--name" {
		p.Name = p.Args[n-1]
	}
	primary, err := p.Primary(files)
	if err != nil {
		return "", err
	}
	output := p.Output
	if output == "" {
		if p.Run || p.Args[0] == "test" {
			return primary.Path, nil
		}
		output = primary.Path
	}
	if strings.HasSuffix(output, "/") || slices.Contains(strings.Split(output, "/"), "..") {
		return "", errors.New("non-local output")
	}
	rel, err := filepath.Rel(p.Dir, abs(p.Dir, output))
	if err != nil || !safePath(rel) {
		return "", errors.New("non-local or private output")
	}
	name := filepath.Base(rel)
	ext := filepath.Ext(primary.Path)
	stem := strings.TrimSuffix(primary.Path, ext)
	dll := ext == ".dll" && p.Args[0] == "build-lib"
	if dll && name != primary.Path {
		return "", errors.New("DLL name differs from import library")
	}
	var publish []store.File
	for _, f := range files {
		switch {
		case f.Path == primary.Path:
			continue
		case f.Path == p.Name+"_zcu.o" || f.Path == p.Name+"_zcu.obj":
			continue
		case (dll || ext == ".exe") && f.Path == stem+".pdb":
			if strings.TrimSuffix(name, filepath.Ext(name)) != stem {
				return "", errors.New("PDB name differs from executable")
			}
		case dll && f.Path == stem+".lib":
			f.Path = original + ".lib"
		default:
			return "", fmt.Errorf("unrecognized compiler companion %q", f.Path)
		}
		publish = append(publish, f)
	}
	out := primary
	out.Path = name
	publish = append(publish, out)
	if err := installOutputs(s, filepath.Dir(abs(p.Dir, rel)), publish); err != nil {
		return "", err
	}
	return primary.Path, nil
}

// Check the entire batch before replacing anything. Keep verified copies on
// the destination filesystem and rename companions before the primary file.
func installOutputs(s *store.Store, dir string, files []store.File) error {
	if err := store.Validate(files); err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
		return errors.New("missing or symlinked output directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, f := range files {
		if filepath.Base(f.Path) != f.Path || !safePath(f.Path) {
			return errors.New("invalid output filename")
		}
		st, err := root.Lstat(f.Path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !st.Mode().IsRegular() {
			return errors.New("special output file")
		}
	}
	tmp, err := os.MkdirTemp(dir, ".gust-publish-*")
	if err != nil {
		return err
	}
	defer root.RemoveAll(filepath.Base(tmp))
	for _, f := range files {
		if err := s.Install(f, filepath.Join(tmp, f.Path)); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := root.Rename(filepath.Join(filepath.Base(tmp), f.Path), f.Path); err != nil {
			return err
		}
	}
	return nil
}
