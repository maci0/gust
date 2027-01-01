package zig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCObjectIncludeSearch(t *testing.T) {
	tool, dir := cTool(t), scratch(t)
	cache := &Sources{Cache: t.TempDir()}
	put(t, dir, "src/unit.c", "#include \"pkg/value.h\"\nint f(void) { return VALUE; }\n")
	put(t, dir, "early/unrelated.h", "#error ignored")
	put(t, dir, "late/pkg/value.h", "#include <detail.h>\n")
	put(t, dir, "late/pkg/detail.h", "#error angle headers do not search beside the includer")
	put(t, dir, "late/detail.h", "#define VALUE 1\n")
	plan := func(includes ...string) Plan {
		t.Helper()
		base := []string{"build-obj", "-target", "aarch64-linux-musl", "-fstrip", "-Osmall"}
		p, err := cache.Plan(tool, "simple", dir, append(append(base, includes...), "src/unit.c"), false)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := plan("-I", filepath.Join(dir, "early"), "-Ilate")
	if p.Local() || p.CLibrary == "" || len(p.Files) != 3 || p.VerifySources(dir) != nil {
		t.Fatalf("unexpected plan %+v", p)
	}
	if !slices.Contains(p.Args, "early") || !slices.Contains(p.Args, "-Ilate") ||
		p.Key() != plan("-I", "early", "-Ilate").Key() || p.Key() == plan("-I", "late", "-Iearly").Key() {
		t.Fatal("search arguments lost their order or retained client paths")
	}
	worker := scratch(t)
	for i, path := range []string{"late/detail.h", "late/pkg/value.h", "src/unit.c"} {
		if p.Files[i].Path != path {
			t.Fatalf("unexpected staging list %+v", p.Files)
		}
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		put(t, worker, path, string(data))
	}
	if q, err := cache.PlanCObject(tool, p.Action, worker); err != nil || q.Local() || q.Key() != p.Key() {
		t.Fatal("worker did not reconstruct the client action", err)
	}
	put(t, dir, "early/unrelated.h", "different")
	if p.VerifySources(dir) != nil || plan("-I", "early", "-Ilate").Key() != p.Key() {
		t.Fatal("unrelated input affected selection")
	}
	for i, path := range []string{"late/detail.h", "early/detail.h", "early/pkg/value.h", "src/pkg/value.h"} {
		put(t, dir, path, "#define VALUE "+strings.Repeat("2", i+1))
		next := plan("-I", "early", "-Ilate")
		if next.Local() || next.Key() == p.Key() || p.VerifySources(dir) == nil {
			t.Fatalf("accepted stale choice after changing %s", path)
		}
		p = next
	}
	if err := os.Remove(filepath.Join(dir, "src/pkg/value.h")); err != nil {
		t.Fatal(err)
	}
	if p.VerifySources(dir) == nil || plan("-I", "early", "-Ilate").Key() == p.Key() {
		t.Fatal("removal did not expose the next candidate")
	}
}

func TestCObjectIncludeFallback(t *testing.T) {
	tool, dir := cTool(t), scratch(t)
	cache := &Sources{Cache: t.TempDir()}
	put(t, dir, "inc/header.h", "#define VALUE 1\n")
	put(t, dir, "inc/sub/value.h", "#define VALUE 2\n")
	put(t, dir, "unit.c", "#include <header.h>\n")
	for alias, target := range map[string]string{"alias": "inc", "first/header.h": "missing", "first/sub": "../inc/sub"} {
		name := filepath.Join(dir, alias)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	local := func(options ...string) {
		t.Helper()
		base := []string{"build-obj", "-target", "x86_64-linux-musl", "-fstrip", "-Osmall"}
		p, err := cache.Plan(tool, "zig", dir, append(append(base, options...), "unit.c"), false)
		if err == nil && (!p.Local() || len(p.Files) != 0) {
			t.Fatalf("unsafe action %q: %+v", options, p)
		}
	}
	for _, path := range []string{".", "inc/../inc", ".git", "alias", "inc/header.h", "first", "=inc", scratch(t)} {
		local("-I", path, "-Iinc")
	}
	local("-cflags", "-Iinc", "--")
	local("-isystem", "inc")
	local(slices.Repeat([]string{"-Iinc"}, 65)...)
	for _, text := range []string{"#include <sub/value.h>", "#include <stdint.h>", "#include \"../header.h\"", "#include MACRO",
		"#include \"header.h\"\n#if __has_include(\"foo.h\")", "#include <missing.h>", "#include <header.h>\n__FILE__"} {
		put(t, dir, "unit.c", text)
		local("-Ifirst", "-Iinc")
	}
	search := cSearch{dirs: []string{"inc"}, lookups: make([]cLookup, maxFacts)}
	if search.resolve(dir, "unit.c", "header.h", false) != "" {
		t.Fatal("unbounded search")
	}
}
