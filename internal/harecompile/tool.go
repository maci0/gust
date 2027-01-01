package harecompile

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/compiler"
	"gust/internal/store"
)

const loader = "/lib64/ld-linux-x86-64.so.2"

type Bundle struct {
	Files []store.File
}

func (b Bundle) Key() string { return key("-tool", b) }

func (b Bundle) Check() error {
	if store.Validate(b.Files) != nil {
		return errUnsupported
	}
	required := map[string]bool{"harec": true, "qbe": true, "libc.so.6": true, "ld-linux-x86-64.so.2": true, "libm.so.6": false}
	for _, f := range b.Files {
		if _, ok := required[f.Path]; !ok || (!f.Exec && (f.Path == "harec" || f.Path == "qbe")) {
			return errUnsupported
		}
		delete(required, f.Path)
	}
	for _, needed := range required {
		if needed {
			return errUnsupported
		}
	}
	return nil
}

type Tools struct {
	Bundle
	Upload []store.File
	stamps map[string]fs.FileInfo
}

func Inspect(ctx context.Context, paths map[string]string) (*Tools, error) {
	t := &Tools{stamps: map[string]fs.FileInfo{}}
	files := map[string]string{}
	for _, name := range []string{"harec", "qbe"} {
		exe := paths[name]
		interp, err := compiler.Interpreter(exe)
		if err != nil || interp != loader || !filepath.IsAbs(exe) {
			return nil, errUnsupported
		}
		files[name] = exe
		list := exec.CommandContext(ctx, loader, "--list", exe)
		list.Env = []string{"LC_ALL=C"}
		data, err := list.Output()
		if err != nil || addLibraries(files, data) != nil {
			return nil, errors.New("unverified Hare runtime")
		}
	}
	if err := t.describe(files); err != nil {
		return nil, err
	}
	if !matches(ctx, paths["harec"], "-v", "harec 0.26.3\n") || !matches(ctx, paths["qbe"], "-h", "amd64_sysv") {
		return nil, errors.New("unverified Hare compiler version")
	}
	return t, t.Verify()
}

func addLibraries(files map[string]string, data []byte) error {
	libs, err := compiler.ParseLibraries(data)
	if err != nil {
		return err
	}
	for _, lib := range libs {
		if !(strings.HasPrefix(lib.Path, "/usr/lib/") || strings.HasPrefix(lib.Path, "/usr/lib64/")) || files[lib.Name] != "" && files[lib.Name] != lib.Path {
			return errUnsupported
		}
		files[lib.Name] = lib.Path
	}
	return nil
}

func (t *Tools) describe(files map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := files[name]
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		t.stamps[path] = info
		f, err := store.Describe(path, name)
		if err != nil {
			return err
		}
		t.Files = append(t.Files, f)
		f.Path = strings.TrimPrefix(path, "/")
		t.Upload = append(t.Upload, f)
	}
	return t.Check()
}

func matches(ctx context.Context, exe, flag, part string) bool {
	cmd := exec.CommandContext(ctx, exe, flag)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	return err == nil && bytes.Contains(out, []byte(part))
}

func (t *Tools) Verify() error {
	for path, before := range t.stamps {
		now, err := os.Stat(path)
		if err != nil || !compiler.SameFile(before, now) {
			return errors.New("Hare toolchain changed")
		}
	}
	return nil
}
