package main

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type artifact struct {
	mode   fs.FileMode
	digest [sha256.Size]byte
	linked [sha256.Size]byte
	link   string
}
type snapshot map[string]artifact

var runpath = regexp.MustCompile(`^\.zig-cache/o/[0-9a-f]{32}$`)

// Pinned dynamic consumers embed a cache ID even on separate plain Zig runs.
// Bind the comparison to the exact library referenced by the loader. Never
// modify the executable or accept path differences outside its RUNPATH.
func linkedDigest(path, root, library string) ([32]byte, error) {
	var digest [32]byte
	data, err := os.ReadFile(path)
	if err != nil {
		return digest, err
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return digest, err
	}
	rp, err := f.DynString(elf.DT_RUNPATH)
	if err != nil || len(rp) != 1 || !runpath.MatchString(rp[0]) {
		return digest, fmt.Errorf("unexpected RUNPATH %q", rp)
	}
	libs, err := f.ImportedLibraries()
	if err != nil || !slices.Contains(libs, library) {
		return digest, fmt.Errorf("no dependency on %s", library)
	}
	i := bytes.Index(data, []byte(rp[0]))
	s := f.Section(".dynstr")
	if i < 0 || bytes.Count(data, []byte(rp[0])) != 1 || s == nil || uint64(i) < s.Offset || uint64(i+len(rp[0])) > s.Offset+s.Size {
		return digest, errors.New("ambiguous ELF path")
	}
	libRoot, err := os.OpenRoot(root)
	if err != nil {
		return digest, err
	}
	defer libRoot.Close()
	path = filepath.Join(rp[0], library)
	if info, err := libRoot.Stat(path); err != nil || !info.Mode().IsRegular() {
		return digest, fmt.Errorf("missing or invalid %s", path)
	}
	lib, err := libRoot.Open(path)
	if err != nil {
		return digest, err
	}
	defer lib.Close()
	clear(data[i : i+len(rp[0])])
	return streamDigest(data, lib)
}

func streamDigest(prefix []byte, src io.Reader) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	check := sha256.New()
	check.Write(prefix)
	if _, err := io.Copy(check, src); err != nil {
		return digest, err
	}
	check.Sum(digest[:0])
	return digest, nil
}

func outputs(dir, library string) (snapshot, error) {
	return snapshotFS(os.DirFS(dir), dir, library)
}

func snapshotFS(tree fs.FS, dir, library string) (snapshot, error) {
	files := snapshot{}
	err := fs.WalkDir(tree, ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		item := artifact{mode: info.Mode() & (os.ModeType | 0111)}
		switch {
		case info.Mode().IsRegular():
			f, err := tree.Open(rel)
			if err != nil {
				return err
			}
			defer f.Close()
			item.digest, err = streamDigest(nil, f)
			if err != nil {
				return err
			}
			if library != "" && (strings.HasPrefix(rel, "bin/") || strings.HasPrefix(rel, "examples/")) {
				item.linked, err = linkedDigest(filepath.Join(dir, rel), filepath.Dir(dir), library)
				if err != nil {
					return err
				}
			}
		case info.Mode()&os.ModeSymlink != 0:
			item.link, err = fs.ReadLink(tree, rel)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("unexpected output type for %q", rel)
		}
		files[rel] = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New("build installed no files under zig-out")
	}
	return files, nil
}

func (ref snapshot) compare(got snapshot, allowed map[string]bool, plain bool) error {
	if maps.Equal(ref, got) {
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(ref)) {
		v, ok := got[k]
		if ok && v.digest != ref[k].digest && v.linked != ([32]byte{}) && v.linked == ref[k].linked && (plain || allowed[k]) {
			allowed[k] = true
			v.digest = ref[k].digest
		}
		if !ok || v != ref[k] {
			return fmt.Errorf("missing or changed output %q", k)
		}
	}
	if len(ref) != len(got) {
		return fmt.Errorf("extra outputs: got %d files, want %d", len(got), len(ref))
	}
	return nil
}
