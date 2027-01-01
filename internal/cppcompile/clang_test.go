package cppcompile

import (
	"bytes"
	"context"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
		"--config=flags", "-Xclang -load", "-include-pch h.pch", "-gen-reproducer", "-mllvm", "-object-file-name=x",
		"-o -", "-o-", "-MD -MF -", "-Wp,-MMD,-", "-m16", "--target=x86_64-linux-gnu -m16"} {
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
	for _, value := range []string{"", "-1", "253402300800"} {
		if p.ConfigureClang([]string{"SOURCE_DATE_EPOCH=" + value}, nil) == nil {
			t.Error("accepted invalid epoch", value)
		}
	}
	for _, name := range []string{"CCC_OVERRIDE_OPTIONS", "CLANG_CONFIG_FILE_SYSTEM_DIR", "LLVM_PROFILE_FILE", "SDKROOT"} {
		if p.ConfigureClang([]string{name + "=override"}, nil) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestClangProbeFailures(t *testing.T) {
	dir := fixture(t, map[string]string{
		"unit.c": "int value;\n",
		"driver": `#!/bin/sh
case "$1" in
-E) echo 'Using built-in specs.' >&2 ;;
-print-file-name=specs) echo /etc/extra-specs ;;
*)
  case "$*" in
    *realmode.S*-###*)
      echo '"-cc1" "-triple" "i386-unknown-linux-code16" "-o" "/tmp/test-123abc.s" "-x" "assembler-with-cpp"' >&2
      echo '"-cc1as" "-triple" "i386-unknown-linux-code16" "/tmp/test-123abc.s"' >&2 ;;
    *-###*) echo '"-cc1" "-triple" "x86_64-pc-linux-gnu" "-emit-obj"' >&2 ;;
    *)
      echo 'gust-inputs: unit.c'
      echo "Selected GCC installation: $PWD/missing" >&2
      echo 'Selected multilib: 32;@m32' >&2
      echo '#include <...> search starts here:' >&2
      echo 'End of search list.' >&2
      ;;
  esac ;;
esac
`})
	exe := filepath.Join(dir, "driver")
	makeExecutable(t, exe)
	tool := &Tool{Bundle: Bundle{Exe: exe}}
	if _, err := tool.inspectGCC(t.Context(), "c"); err == nil || !strings.Contains(err.Error(), "external GCC specs") {
		t.Fatal("external specs", err)
	}
	tool.Clang = true
	args := []string{"-c", "unit.c"}
	p, err := Parse(dir, args)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := new(Planner).Plan(t.Context(), tool, dir, args, nil, p); err == nil || !strings.Contains(err.Error(), "crtbegin.o") {
		t.Fatal("unavailable GCC marker", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "missing"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "missing", "crtbegin.o"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	asm := []string{"--target=x86_64-linux-gnu", "-c", "realmode.S", "-m16"}
	assembly, err := Parse(dir, asm)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := new(Planner).Plan(t.Context(), tool, dir, asm, nil, assembly); err == nil || !strings.Contains(err.Error(), "32/crtbegin.o") {
		t.Fatal("unavailable multilib marker", err)
	}
	if err := p.verifyClang(exec.Command(exe), nil, store.Sum(nil)); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatal("mismatched driver plan", err)
	}
	tool.Exe = filepath.Join(dir, "absent")
	if _, err := tool.inspectGCC(t.Context(), "c"); err == nil || !strings.Contains(err.Error(), "unverified GCC specs") {
		t.Fatal("missing specs", err)
	}
	if _, _, err := new(Planner).Plan(t.Context(), tool, dir, args, nil, p); err == nil || !strings.Contains(err.Error(), "discovery") {
		t.Fatal("missing Clang", err)
	}
}

func TestClangSandboxFailure(t *testing.T) {
	dir := fixture(t, map[string]string{"unit.c": "int value;\n"})
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "unit.c")
	f, err := store.Describe(source, source[1:])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(f, source); err != nil {
		t.Fatal(err)
	}
	b := Bundle{Clang: true, Exe: "/bin/clang", Frontend: "/usr/bin/clang"}
	a := Action{Dir: dir, ToolID: b.Key(), ClangPlan: store.Sum(nil), Args: []string{"-c", "unit.c"},
		Files: []store.File{f}, Links: []Link{{"/bin", "/bin"}}}
	compile := func(reason string) {
		t.Helper()
		if _, err := a.Compile(t.Context(), b, t.TempDir(), s, new(time.Duration)); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatal("expected", reason, "got", err)
		}
	}
	compile("too many symbolic links")
	a.Links = nil
	compile("discovery failed")
}

func TestClangSandbox(t *testing.T) {
	if os.Getenv("GUST_TEST_CLANG") == "" {
		t.Skip("set GUST_TEST_CLANG=1 to stage Clang and run Bubblewrap")
	}
	dir := fixture(t, map[string]string{
		"unit.cc":                 "#include <value.h>\nstatic_assert(VALUE==1); int f(){return VALUE;}\n",
		"sdk/usr/include/value.h": "#define VALUE 1\n",
	})
	tool, err := Inspect(t.Context(), "/usr/bin/clang++", "c++")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--target=aarch64-linux-gnu", "--sysroot=sdk", "-c", "-g", "-MD", "unit.cc"}
	p, err := Parse(dir, args)
	if err != nil {
		t.Fatal(err)
	}
	a, check, err := new(Planner).Plan(t.Context(), tool, dir, args, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range slices.Concat(tool.Files, a.Files) {
		if err := s.Import(f, "/"+f.Path); err != nil {
			t.Fatal(err)
		}
	}
	staged := filepath.Join(t.TempDir(), "compiler")
	if err := s.Stage(tool.Files, staged); err != nil {
		t.Fatal(err)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	result, err := a.Compile(t.Context(), tool.Bundle, staged, s, new(time.Duration))
	if err != nil {
		t.Fatal(err)
	}
	cmd := compilerCommand(t.Context(), tool.Exe, args...)
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plain compile: %v %s", err, data)
	}
	for _, f := range result.Files {
		data, err := os.ReadFile("/" + f.Path)
		if err != nil || store.Sum(data) != f.Hash {
			t.Fatal("plain output mismatch", f.Path, err)
		}
		if strings.HasSuffix(f.Path, ".o") {
			obj, err := elf.NewFile(bytes.NewReader(data))
			if err != nil || obj.Machine != elf.EM_AARCH64 || obj.Type != elf.ET_REL {
				t.Fatal("wrong cross object", err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "sdk/usr/include/value.h"), []byte("#define VALUE 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bad, _, err := new(Planner).Plan(t.Context(), tool, dir, args, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range bad.Files {
		if err := s.Import(f, "/"+f.Path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bad.Compile(t.Context(), tool.Bundle, staged, s, new(time.Duration)); err == nil || !strings.Contains(err.Error(), "worker Clang:") {
		t.Fatal("expected the Clang diagnostic", err)
	}
}

func TestClangDriverDigest(t *testing.T) {
	const command = `"/usr/bin/clang-20" "-cc1" "-triple" "x86_64-pc-linux-gnu" `
	p := Invocation{Language: "c"}
	for _, text := range []string{
		"Configuration file: /opt/compiler.cfg\n" + command + `"-emit-obj"`,
		command + `"-include-pch" "foo.pch" "-emit-obj"`, command + `"-S"`,
		`"-cc1" "-triple" "aarch64-unknown-linux-gnu" "-emit-obj"`,
		`"-cc1" "-triple" "x86_64-w64-windows-gnu" "-emit-obj"`,
	} {
		if _, err := p.driverDigest(text); err == nil {
			t.Error("accepted", text)
		}
	}
	p.Language = "assembler-with-cpp"
	const stages = command + `"-o" "/tmp/f-abc123.s" "-x" "assembler-with-cpp"
 "/usr/bin/clang-20" "-cc1as" "-triple" "x86_64-pc-linux-gnu" "/tmp/f-abc123.s"`
	digest, err := p.driverDigest(stages)
	if err != nil {
		t.Fatal(err)
	}
	for _, alternate := range []string{"/other/tmp/f-def456.s", "/tmp/f-000000.s"} {
		if _, err := p.driverDigest(strings.Replace(stages, "/tmp/f-abc123.s", alternate, 1)); err == nil {
			t.Error("accepted stages with different temporary files")
		}
		if d, err := p.driverDigest(strings.ReplaceAll(stages, "/tmp/f-abc123.s", alternate)); err != nil || d != digest {
			t.Fatal("temporary file changed digest", err)
		}
	}
	if _, err := p.clangDryRun(exec.Command(filepath.Join(t.TempDir(), "missing"))); err == nil {
		t.Fatal("missing driver")
	}
	p.code16 = true
	if _, err := p.driverDigest(strings.Replace(stages, "x86_64-pc-linux-gnu", "i386-unknown-linux-code16", 1)); err == nil {
		t.Fatal("assembler used another target")
	}
	args := []string{"-c", "entry.S", "--target=x86_64-linux-gnu", "-m16", "--target=x86_64-linux-gnu"}
	p, err = Parse("/work", args)
	if err != nil || !p.code16 || p.checkClang(args) != nil {
		t.Fatal("Kbuild real-mode assembly rejected", err)
	}
	if _, err := p.driverDigest(strings.ReplaceAll(stages, "x86_64-pc-linux-gnu", "i386-unknown-linux-code16")); err != nil {
		t.Fatal(err)
	}
}

func TestClangManifest(t *testing.T) {
	if _, err := Inspect(t.Context(), "/tmp/clang", "c"); err == nil {
		t.Fatal("accepted non-system compiler")
	}
	b := Bundle{Exe: "/usr/bin/clang", Clang: true}
	if b.Check() == nil {
		t.Fatal("accepted empty toolchain")
	}
	b.Loader = loader
	b.Files = []store.File{{Path: "usr/bin/clang", Hash: store.Sum(nil), Exec: true}}
	if b.Check() == nil {
		t.Fatal("accepted unverified frontend")
	}
	fake := &Tool{Bundle: b}
	if _, err := fake.inspectPrograms(t.Context()); err == nil {
		t.Fatal("accepted empty program path")
	}
	fake.Exe = "/missing/clang"
	if _, err := fake.inspectClang(t.Context()); err == nil {
		t.Fatal("accepted missing compiler")
	}
	if _, err := os.Stat("/usr/bin/clang"); err == nil {
		cancelled, cancel := context.WithCancel(t.Context())
		cancel()
		fake.Exe = "/usr/bin/clang"
		if _, err := fake.inspectClang(cancelled); err == nil {
			t.Fatal("accepted failed version probe")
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
	change("unit.c", "#include \"one.h\"\n#include \"two.h\"\n")
	for _, name := range []string{"one.h", "two.h"} {
		change(name, "#pragma once\n")
	}
	if _, _, err := plan(); err == nil || !strings.Contains(err.Error(), "#pragma once") {
		t.Fatal("ambiguous header identity", err)
	}
	change("two.h", "int x;\n")
	change("one.h.gch", "")
	if _, _, err := plan(); err == nil || !strings.Contains(err.Error(), "precompiled") {
		t.Fatal("precompiled header", err)
	}
	p := Invocation{raw: []string{"-c", "unit.c", "-DCHANGED=1"}}
	if _, err := p.clangPlan(t.Context(), tool.Exe, Action{Dir: dir, Args: []string{"-c", "unit.c"}}); err == nil {
		t.Fatal("accepted changed response file")
	}
	if _, _, err := plan("-march=native"); err == nil {
		t.Fatal("accepted native option")
	}
	if _, _, err := plan("-std=wrong"); err == nil {
		t.Fatal("invalid driver option")
	}
	for _, tc := range []struct{ content, flag string }{
		{"const char stamp[] = __TIME__;", "-fno-diagnostics-show-option"},
		{"const char stamp[] = NOW;", "-Wp,-DOTHER=1,-DNOW=__TIME__"},
		{"#if FOUND\nint seen;\n#endif", `-Wp,-DFOUND=__has_include("later.h")`},
		{"#define JOIN(a,b) a##b\nconst char stamp[] = JOIN(__TI,ME__);", "-w"},
		{"#pragma clang diagnostic ignored \"-Wdate-time\"\n#define JOIN(a,b) a##b\nconst char stamp[] = JOIN(__TI,ME__);", "-O2"},
		{"#pragma clang diagnostic ignored \"-Weverything\"\n#define JOIN(a,b) a##b\nconst char stamp[] = JOIN(__DA,TE__);", "-O2"},
	} {
		change("unit.c", tc.content+"\n")
		if _, _, err := plan(tc.flag); err == nil {
			t.Error("accepted hidden input", tc.flag)
		}
	}
	change("unit.c", "const char stamp[] = __TIME__;\n")
	key := func(epoch string) string {
		args := []string{"-c", "unit.c"}
		env := []string{"SOURCE_DATE_EPOCH=" + epoch}
		p, err := Parse(dir, args)
		if err != nil || p.ConfigureClang(env, args) != nil {
			t.Fatal("invalid epoch or invocation", err)
		}
		a, _, err := pl.Plan(t.Context(), tool, dir, args, env, p)
		if err != nil {
			t.Fatal(err)
		}
		return a.Key()
	}
	if key("1") == key("2") {
		t.Fatal("changing the epoch reused an object")
	}
}
