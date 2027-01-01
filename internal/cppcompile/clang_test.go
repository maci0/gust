package cppcompile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/store"
)

func TestClangAdmission(t *testing.T) {
	b := Bundle{Clang: true, Exe: "/usr/bin/clang++", Frontend: "/usr/lib/llvm-19/bin/clang"}
	a := Action{Dir: "/work", ToolID: b.Key(), ClangPlan: store.Sum(nil), Files: []store.File{{Path: "work/unit.cc", Hash: store.Sum(nil)}}}
	for _, flags := range []string{"", "-std=c++20 -fno-exceptions -fno-rtti", "-target x86_64-linux-gnu -g",
		"--target=aarch64-unknown-linux-gnu --sysroot=/sysroot -march=armv8-a", "-Wp,-MMD,tmp.d -fintegrated-as -fno-PIE -falign-functions=16 -fstrict-flex-arrays=3"} {
		a.Args = append([]string{"-c", "unit.cc"}, strings.Fields(flags)...)
		if _, err := a.Validate(b); err != nil {
			t.Errorf("%s: %v", flags, err)
		}
	}
	for _, flags := range []string{"-m32", "-march=native", "-mtune=native", "-mcpu=native+crc", "-Wa,-march=native",
		"-target", "--target=", "-target aarch64-linux-gnu --target=x86_64-linux-gnu", "--target=aarch64-apple-darwin",
		"-fno-integrated-as", "-ftime-trace", "-fplugin=foo", "-fpass-plugin=foo", "-fmodule-mapper=mapper",
		"-fmodules", "-fmodules-cache-path=cache", "-fprofile-instr-generate", "-fdiagnostics-log-file=log",
		"--config=flags", "-Xclang -load", "-include-pch h.pch", "-gen-reproducer", "-mllvm", "-object-file-name=x"} {
		a.Args = append([]string{"-c", "unit.cc"}, strings.Fields(flags)...)
		if _, err := a.Validate(b); err == nil {
			t.Errorf("worker accepted %s", flags)
		}
	}
	a.Args = []string{"-c", "unit.c"}
	a.ClangPlan = ""
	if _, err := a.Validate(b); err == nil {
		t.Fatal("missing Clang plan")
	}
	gcc := Bundle{Exe: "/usr/bin/gcc"}
	a.ToolID = gcc.Key()
	a.Args = append(a.Args, "--target=aarch64-linux-gnu")
	if _, err := a.Validate(gcc); err == nil {
		t.Fatal("explicit target reached GCC")
	}
	var p Invocation
	if err := p.ConfigureClang([]string{"CLANG_FLAGS=--target=x86_64-linux-gnu", "LLVM_IAS=1"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"CCC_OVERRIDE_OPTIONS", "CLANG_CONFIG_FILE_SYSTEM_DIR", "LLVM_PROFILE_FILE", "SDKROOT"} {
		if p.ConfigureClang([]string{name + "=override"}, nil) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestInstalledClang(t *testing.T) {
	tool, err := Inspect(t.Context(), "/usr/bin/clang", "c")
	if err != nil {
		t.Skip("unsupported system Clang:", err)
	}
	dir := fixture(t, map[string]string{
		"unit.c":                  "#include <scale.h>\n#if __has_include(\"later.h\")\nint seen;\n#endif\nint f(void) { return SCALE; }\n",
		"sdk/usr/include/scale.h": "#define SCALE 1\n",
		"options":                 "--sysroot=sdk -MMD -c unit.c",
	})
	pl := new(Planner)
	plan := func(extra ...string) (Action, func() error, error) {
		raw := append([]string{"@options"}, extra...)
		args, err := Expand(dir, raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Parse(dir, args)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.ConfigureClang([]string{"HOME=/private", "NO_COLOR=yes"}, raw); err != nil {
			t.Fatal(err)
		}
		return pl.Plan(t.Context(), tool, dir, args, []string{"LC_ALL=C"}, p)
	}
	must := func(extra ...string) (Action, func() error) {
		a, verify, err := plan(extra...)
		if err != nil {
			t.Fatal(err)
		}
		if !store.ValidHash(a.ClangPlan) || !slices.Equal(a.Env, []string{"LC_ALL=C", "PWD=" + dir, "NO_COLOR=1"}) {
			t.Fatal("missing plan or unexpected environment", a.Env)
		}
		return a, verify
	}
	native, _ := must()
	cross := func() (Action, func() error) { return must("--target=aarch64-linux-gnu") }
	a, verify := cross()
	if verify() != nil || a.Key() == native.Key() || a.ClangPlan == native.ClangPlan {
		t.Fatal("incorrect target selection")
	}
	change := func(path, data string) {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	change("sdk/usr/include/scale.h", "#define SCALE 2\n")
	edited, _ := cross()
	if verify() == nil || edited.Key() == a.Key() {
		t.Fatal("reused edited sysroot")
	}
	change("later.h", "")
	added, _ := cross()
	if added.Key() == edited.Key() {
		t.Fatal("reused negative header probe")
	}
	change("options", "-c unit.c")
	if _, _, err := plan(); err == nil {
		t.Fatal("accepted missing header")
	}
}
