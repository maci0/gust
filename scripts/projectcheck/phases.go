package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Misses are explicit, independent of what Gust reports. Edits accumulate.
// Removing the extra module must restore the key from before it was added.
type phase struct {
	name                             string
	file, data                       string
	misses                           []string
	test, fail, extra, option, cross bool
	delta, first                     int
}

func programs(n int) []string {
	names := make([]string, n)
	for i := range n {
		names[i] = fmt.Sprintf("part%d", i)
	}
	return names
}

func phases(size int, seed uint64, pkg string) []phase {
	all := programs(size)
	first := []string{"part0"}
	return []phase{
		{name: "cold", misses: append(all, "generator", "fixed", "dynamic", "capp", "consumer", "computed")},
		{name: "warm"},
		{name: "clean"},
		{name: "tests", test: true, misses: []string{"unit"}},
		{name: "shared", file: "level5.zig", data: value(2), misses: all, delta: 1},
		{name: "generator", file: "number.txt", data: "8", misses: []string{"generator", "part0"}, delta: 1, first: 5},
		{name: "package", file: pkg, data: value(7), misses: first, delta: 1, first: 7},
		{name: "option", misses: first, delta: 1, option: true, first: 10},
		{name: "script", file: "build.zig", data: strings.Replace(buildScript, "SIZE", fmt.Sprint(size), 1) + "\n", delta: 1, option: true, first: 10},
		{name: "add-module", file: "part0.zig", data: part(0, seed, true), extra: true, misses: first, delta: 1, option: true, first: 16},
		{name: "remove-module", file: "part0.zig", data: part(0, seed, false), delta: 1, option: true, first: 10},
		{name: "deleted", delta: 1, option: true, first: 10},
		{name: "library", file: "dynamic.zig", data: "export fn dynamic() u8 { return 9; }\n", misses: []string{"dynamic", "consumer"}, delta: 1, option: true, first: 10},
		{name: "relinked", delta: 1, option: true, first: 10},
		{name: "embed", file: "café data.txt", data: "B\n", misses: append(all, "computed"), delta: 2, option: true, first: 10},
		{name: "fail-test", test: true, fail: true, misses: []string{"unit"}},
		{name: "fail-again", test: true, fail: true},
		{name: "syntax", file: "bad.zig", data: "const x = \"", fail: true},
	}
}

func (s *suite) phase(ctx context.Context, p phase) error {
	if p.file != "" {
		if err := write(s.dir, p.file, p.data); err != nil {
			return err
		}
	}
	switch p.name {
	case "clean":
		for _, path := range []string{"zig-out", ".zig-cache"} {
			if err := os.RemoveAll(filepath.Join(s.dir, path)); err != nil {
				return err
			}
		}
	case "deleted":
		if err := os.Remove(filepath.Join(s.dir, "zig-out/bin/part0")); err != nil {
			return err
		}
	}
	args := []string{"build", "-Doptimize=" + s.opt, fmt.Sprintf("-j%d", s.jobs)}
	if p.test {
		args = append(args, "test", "--summary", "all")
	} else if p.name == "syntax" {
		args = []string{"build-obj", "bad.zig", "-femit-bin=bad.o"}
	} else {
		if p.option {
			args = append(args, "-Dvalue=4")
		}
		if p.extra {
			args = append(args, "-Dextra=true")
		}
	}
	r, err := s.invoke(ctx, p, args)
	if err != nil {
		return err
	}
	if !p.test && !p.fail {
		r.files, err = s.outputs(ctx, p)
		if err != nil {
			return err
		}
	}
	if p.name == "syntax" {
		// Zig may leave a partial output. Require precisely the plain result.
		if data, err := os.ReadFile(filepath.Join(s.dir, "bad.o")); err == nil {
			r.files = map[string][32]byte{"bad.o": sha256.Sum256(data)}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return s.compare(p.name, r)
}
