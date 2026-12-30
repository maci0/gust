package rustcompile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/store"
)

func leafArgs() []string {
	return []string{"--crate-name", "leaf", "--edition=2021", "/src/leaf/lib.rs", "--crate-type", "lib",
		"--error-format=json", "--json=diagnostic-rendered-ansi,artifacts", "--emit=dep-info,metadata,link",
		"-C", "metadata=abc", "-C", "extra-filename=-abc", "--out-dir", "/target/deps"}
}

func TestLeafCompilerBoundary(t *testing.T) {
	p, err := Parse(leafArgs())
	if err != nil || !slices.Equal(p.outputNames(), []string{"leaf-abc.d", "libleaf-abc.rlib", "libleaf-abc.rmeta"}) {
		t.Fatalf("leaf invocation = %+v, %v", p, err)
	}
	for _, tc := range []struct {
		option []string
		reason string
	}{
		{[]string{"--extern", "dep=/target/libdep.rlib"}, "external crate"},
		{[]string{"-L", "native=/target/build"}, "library search path"},
		{[]string{"-C", "incremental=/target"}, "unsupported code generation option"},
		{[]string{"-C", "linker=/usr/bin/cc"}, "unsupported code generation option"},
		{[]string{"--crate-type", "proc-macro"}, "procedural macro"},
		{[]string{"--print", "file-names", "--crate-type", "proc-macro"}, "compiler query"},
	} {
		_, err := Parse(append(leafArgs(), tc.option...))
		if err == nil || err.Error() != tc.reason {
			t.Errorf("%v: got %v, want %s", tc.option, err, tc.reason)
		}
	}
}

func TestRustDependencyReport(t *testing.T) {
	report := "/target/leaf.d: lib.rs /src/leaf/sub.rs\n\nlib.rs:\n/src/leaf/sub.rs:\n\n" +
		"# env-dep:GITHUB_SHA\n# env-dep:CARGO_PKG_NAME=leaf\n"
	file := filepath.Join(t.TempDir(), "leaf.d")
	if err := os.WriteFile(file, []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := readDependencies(file, "/src/leaf")
	if err != nil || !slices.Equal(d.paths, []string{"/src/leaf/lib.rs", "/src/leaf/sub.rs"}) ||
		len(d.env) != 2 || d.env[1].Name != "GITHUB_SHA" || d.env[1].Value != nil {
		t.Fatalf("dependency report %+v, %v", d, err)
	}

	a := Action{Env: d.env}
	unsetKey := a.Key()
	revision := strings.Repeat("a", 40)
	a.Env[1].Value = &revision
	if a.Key() == unsetKey || !shareVariable(a.Env[1], "/src/leaf") {
		t.Fatal("setting a previously absent revision must change the key")
	}
	credential := "fixture-secret"
	if shareVariable(Variable{Name: "GITHUB_TOKEN", Value: &credential}, "/src/leaf") {
		t.Fatal("compile-time credentials must stay local")
	}
	a.Files = []store.File{{Path: "src/leaf/lib.rs", Hash: store.Sum([]byte("old"))}}
	before := a.Key()
	a.Files[0].Hash = store.Sum([]byte("new"))
	if a.Key() == before {
		t.Fatal("editing a source must change the key")
	}

	for _, changed := range []string{
		strings.ReplaceAll(report, "/src/leaf/sub.rs", "/outside/sub.rs"),
		strings.ReplaceAll(report, "sub.rs", "sub\\ file.rs"),
		strings.Replace(report, "\n/src/leaf/sub.rs:\n", "\n", 1),
	} {
		if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readDependencies(file, "/src/leaf"); err == nil {
			t.Errorf("accepted invalid dependency report %q", changed)
		}
	}
}
