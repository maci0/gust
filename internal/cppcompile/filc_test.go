package cppcompile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/compiler"
	"gust/internal/store"
)

func filcBundle() Bundle {
	b := Bundle{FilC: true, Clang: true, Exe: "/tools/build/bin/filcc", Frontend: "/tools/build/bin/clang-20",
		Loader: loader, Runtime: []compiler.Library{{Name: filepath.Base(loader), Path: "/usr/lib/ld-linux-x86-64.so.2"}}}
	b.Files = []store.File{{Path: b.Frontend[1:], Hash: filcDigest, Size: 1, Exec: true}}
	for _, name := range append(b.filcRuntime(), locale, b.Runtime[0].Path) {
		b.Files = append(b.Files, store.File{Path: name[1:], Size: 1, Hash: store.Sum([]byte(name))})
	}
	return b
}

func TestFilCManifest(t *testing.T) {
	b := filcBundle()
	for _, alias := range []string{"filcc", "fil++", "clang", "clang++"} {
		b.Exe = "/tools/build/bin/" + alias
		if err := b.Check(); err != nil {
			t.Fatal(alias, err)
		}
	}
	a := Action{Dir: "/project", ToolID: b.Key(), ClangPlan: store.Sum(nil), Args: []string{"-c", "unit.c"},
		Files: []store.File{{Path: "project/unit.c", Hash: store.Sum(nil)}}}
	key := a.Key()
	if _, err := a.Validate(b); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Bundle){
		func(x *Bundle) { x.FilC = false },
		func(x *Bundle) { x.Clang = false },
		func(x *Bundle) { x.Exe = "/usr/bin/clang" },
		func(x *Bundle) { x.Frontend = "/usr/bin/clang" },
		func(x *Bundle) { x.Files[0].Hash = store.Sum(nil) },
		func(x *Bundle) { x.Files[1].Size = 0 },
		func(x *Bundle) { x.Files = slices.Delete(x.Files, 1, 2) },
		func(x *Bundle) { x.Files[1].Path = "private/extra" },
	} {
		other := b
		other.Files = slices.Clone(b.Files)
		mutate(&other)
		if other.Check() == nil || other.Key() == b.Key() {
			t.Error("accepted invalid Fil-C bundle")
		}
		if _, err := a.Validate(other); err == nil {
			t.Error("accepted action against a different compiler")
		}
	}
	for i := range b.filcRuntime() {
		other := b
		other.Files = slices.Clone(b.Files)
		other.Files[i+1].Hash = store.Sum(nil)
		a.ToolID = other.Key()
		if a.Key() == key {
			t.Error("runtime edit reused the original action")
		}
	}
}

func TestFilCAdmission(t *testing.T) {
	b := filcBundle()
	for _, args := range []string{"-c unit.S", "-c unit.c -gsplit-dwarf", "-c unit.c --target=aarch64-linux-gnu",
		"-c unit.c --sysroot=custom", "-c unit.c -flto=thin", "-c unit.c -march=native", "-c unit.c --filc-cosmo"} {
		a := Action{Dir: "/project", ToolID: b.Key(), ClangPlan: store.Sum(nil), Args: strings.Fields(args),
			Files: []store.File{{Path: "project/unit.c", Hash: store.Sum(nil)}}}
		if _, err := a.Validate(b); err == nil {
			t.Error("accepted", args)
		}
	}
	dir := fixture(t, map[string]string{"build/bin/clang-20": "not Fil-C", "pizfix/lib/filc_crt.o": "crt"})
	exe := filepath.Join(dir, "build/bin/filcc")
	if _, err := Inspect(t.Context(), exe, "c"); err == nil {
		t.Fatal("missing driver")
	}
	if err := os.Symlink("clang-20", exe); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(t.Context(), exe, "c"); err == nil {
		t.Fatal("accepted unverified executable")
	}
	if err := os.Truncate(filepath.Join(dir, "build/bin/clang-20"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(t.Context(), exe, "c"); err == nil {
		t.Fatal("accepted an empty toolchain file")
	}
	for _, name := range []string{"filcc", "fil++", "clang", "clang++"} {
		if !IsFilC(filepath.Join(dir, "build/bin", name)) {
			t.Error("missed alias", name)
		}
	}
	if IsFilC("/usr/bin/clang") || IsFilC("/usr/bin/gcc") {
		t.Fatal("ordinary compiler classified as Fil-C")
	}
}

func TestInstalledFilC(t *testing.T) {
	exe := os.Getenv("GUST_TEST_FILC")
	if exe == "" {
		t.Skip("set GUST_TEST_FILC to the Fil-C 0.687 filcc driver")
	}
	tool, err := Inspect(t.Context(), exe, "c")
	if err != nil {
		t.Fatal(err)
	}
	dir := fixture(t, map[string]string{"unit.c": "#include <stdio.h>\n#include \"scale.h\"\nint f(void){return SCALE;}\n", "scale.h": "#define SCALE 1\n"})
	args := []string{"-c", "-MD", "unit.c"}
	p, err := Parse(dir, args)
	if err != nil {
		t.Fatal(err)
	}
	planner := new(Planner)
	plan := func() (Action, func() error) {
		t.Helper()
		a, verify, err := planner.Plan(t.Context(), tool, dir, args, nil, p)
		if err != nil || verify() != nil {
			t.Fatal("invalid Fil-C action", err)
		}
		return a, verify
	}
	a, verify := plan()
	if !slices.ContainsFunc(a.Files, func(f store.File) bool { return strings.HasSuffix(f.Path, "/pizfix/include/stdio.h") }) {
		t.Fatal("Fil-C system header omitted")
	}
	if err := os.WriteFile(filepath.Join(dir, "scale.h"), []byte("#define SCALE 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	edited, _ := plan()
	if a.Key() == edited.Key() || verify() == nil {
		t.Fatal("Fil-C edit did not invalidate")
	}
	if err := os.WriteFile(filepath.Join(dir, "unit.c"), []byte("const char *stamp = __TIME__;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := planner.Plan(t.Context(), tool, dir, args, nil, p); err == nil || !strings.Contains(err.Error(), "Fil-C") {
		t.Fatal("unseeded Fil-C clock did not stay local", err)
	}
	seeded := func(epoch string) string {
		t.Helper()
		a, _, err := planner.Plan(t.Context(), tool, dir, args, []string{"SOURCE_DATE_EPOCH=" + epoch}, p)
		if err != nil {
			t.Fatal(err)
		}
		return a.Key()
	}
	if seeded("1000") == seeded("2000") {
		t.Fatal("Fil-C reused a clock expansion across epochs")
	}
	const hidden = `#pragma clang diagnostic ignored "-Wdate-time"
#define JOIN(a,b) a ## b
const char *stamp = JOIN(__TI,ME__);
`
	if err := os.WriteFile(filepath.Join(dir, "unit.c"), []byte(hidden), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := planner.Plan(t.Context(), tool, dir, args, nil, p); err == nil {
		t.Fatal("cached an unseeded clock expansion hidden by a pragma and token pasting")
	}
}
