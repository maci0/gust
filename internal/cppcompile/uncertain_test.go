package cppcompile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssemblerIncludeComment(t *testing.T) {
	doc := "/*\n * Example: asm(\".include file\")\n */\n"
	if inspect([]byte(doc)).unsure {
		t.Fatal("treated documentation as a file read")
	}
	for _, text := range []string{
		doc + "asm(\".include file\");", "/*\n */\nasm(\".include file\");",
		"/*\n *\\\n/ asm(\".include file\");", "// continued\\\n" + doc,
		"R\"(\n/*\n.include file\n)\"", "/*\n.incbin x\n*/",
	} {
		if !inspect([]byte(text)).unsure {
			t.Errorf("accepted ambiguous input %q", text)
		}
	}
}

func TestAssemblyCommentEditInvalidatesPlan(t *testing.T) {
	tool := gcc(t)
	dir := fixture(t, map[string]string{"one.c": "#include \"one.h\"\nint one;\n", "one.h": "/*\n * asm(\".include file\")\n */\n"})
	args := []string{"-c", "one.c"}
	p, err := Parse(dir, args)
	if err != nil {
		t.Fatal(err)
	}
	var planner Planner
	plan := func() (Action, func() error, error) {
		return planner.Plan(context.Background(), tool, dir, args, []string{"LC_ALL=C"}, p)
	}
	_, unchanged, err := plan()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one.h"), []byte("asm(\".include file\");\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if unchanged() == nil {
		t.Fatal("accepted edit to a scanned header")
	}
	if _, _, err = plan(); err == nil {
		t.Fatal("planned a real assembler include")
	}
}

// Whatever the scan cannot follow completely has to stay with the local
// compiler, and its result must not be stored.
func TestUncertainSourcesStayLocal(t *testing.T) {
	tool := gcc(t)
	query := func(text string) string { return text + "\nint one;\n#endif\n" }
	files := map[string]string{
		"blob.bin": "data", "opt.h": "", "p.h": "", "plain.c": "int x;\n",
		"incbin.c":  "__asm__(\".incbin \\\"blob.bin\\\"\");\n",
		"include.c": "__asm__(\".include \\\"k.inc\\\"\");\n",
		"hidden.c":  "#pragma GCC diagnostic ignored \"-Wdate-time\"\nconst char *t = __TIME__;\n",
		"depends.c": "#pragma GCC dependency \"opt.h\"\nint x;\n",
		"inner.c":   query("#if __has_include(/* c */ \"opt.h\")"),
		"split.c":   query("#if __has_include( \\\n \"opt.h\")"),
		"outer.c":   query("#if __has_include /* c */ (\"opt.h\")"),
		"arg.c":     "#if HAVE\nint one;\n#endif\n",
		"when.c":    "const char *t = T;\n",
	}
	dir := fixture(t, files)
	plan := func(args ...string) (Action, error) {
		t.Helper()
		p, err := Parse(dir, args)
		if err != nil {
			return Action{}, err
		}
		var pl Planner
		a, _, err := pl.Plan(context.Background(), tool, dir, args, []string{"LC_ALL=C"}, p)
		return a, err
	}
	for _, args := range [][]string{
		{"-c", "incbin.c"}, {"-c", "include.c"}, {"-c", "hidden.c"}, {"-c", "depends.c"}, {"-c", "inner.c"}, {"-c", "split.c"}, {"-c", "outer.c"},
		{"-DHAVE=__has_include(\"opt.h\")", "-c", "arg.c"}, {"-D", "HAVE=__has_include(\"opt.h\")", "-c", "arg.c"},
		{"-DT=__TIME__", "-c", "when.c"}, {"-DT=__TIMESTAMP__", "-c", "when.c"},
	} {
		if _, err := plan(args...); err == nil {
			t.Errorf("planned %q", args)
		}
	}
	for _, args := range [][]string{{"-c", "plain.c"}, {"-D__TIME__=\"none\"", "-Wno-builtin-macro-redefined", "-c", "plain.c"}} {
		if _, err := plan(args...); err != nil {
			t.Errorf("%q: %v", args, err)
		}
	}
}

// A finished comment before a query does not hide it.
func TestQueriesAfterComments(t *testing.T) {
	for _, text := range []string{
		"#if /* https://example.org */ __has_include(\"opt.h\")\n",
		"/* a comment\n * ends here */ #if __has_include(\"opt.h\")\n",
		"#if __has_include(\"opt.h\") // why\n",
	} {
		if f := inspect([]byte(text)); len(f.tests) != 1 || f.unsure {
			t.Errorf("%q: %+v", text, f)
		}
	}
	for _, text := range []string{
		"// __has_include(\"opt.h\")\n", "#endif /* __has_include (x) */\n", " * __has_include(<x.h>) in a comment\n",
		"#ifdef __has_include\n", "#if defined(__has_include)\n", "#if defined __has_include && 1\n",
	} {
		if f := inspect([]byte(text)); len(f.tests)+len(f.computed)+len(f.wrappers) != 0 || f.unsure {
			t.Errorf("%q: %+v", text, f)
		}
	}
}

func TestPrecompiledHeadersStayLocal(t *testing.T) {
	tool := gcc(t)
	dir := fixture(t, map[string]string{"p.h": "#define V 1\n", "a.c": "#include \"p.h\"\nint v = V;\n"})
	args := []string{"-c", "a.c"}
	plan := func(wantPCH bool) {
		t.Helper()
		p, err := Parse(dir, args)
		if err != nil {
			t.Fatal(err)
		}
		var pl Planner
		_, _, err = pl.Plan(t.Context(), tool, dir, args, []string{"LC_ALL=C"}, p)
		if (err != nil) != wantPCH || err != nil && !strings.Contains(err.Error(), "precompiled") {
			t.Fatalf("%v: want PCH rejection %v, got %v", args, wantPCH, err)
		}
	}
	plan(false)
	cmd := compilerCommand(t.Context(), tool.Exe, "-x", "c-header", "p.h", "-o", "p.h.gch")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// GCC reads this file instead of the header, even if it is out of date.
	plan(true)
	// It also finds one in an earlier directory that lacks the header itself.
	if err := os.MkdirAll(filepath.Join(dir, "pch"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "p.h.gch"), filepath.Join(dir, "pch", "p.h.gch")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte("#include <p.h>\nint v = V;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args = []string{"-Ipch", "-I.", "-c", "a.c"}
	plan(true)
	// Quoted includes first search the source directory, even without -I.
	if err := os.WriteFile(filepath.Join(dir, "pch", "read.c"), []byte("#include \"p.h\"\nint v = V;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args = []string{"-I.", "-c", "pch/read.c"}
	plan(true)
	// A .gch may itself be a directory of candidate PCH files.
	if err := os.Mkdir(filepath.Join(dir, "p.h.gch"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "pch/p.h.gch"), filepath.Join(dir, "p.h.gch/variant")); err != nil {
		t.Fatal(err)
	}
	args = []string{"-I.", "-include", "p.h", "-c", "a.c"}
	plan(true)
	// An explicitly named .gch dependency also stays local.
	if err := os.WriteFile(filepath.Join(dir, "plain.gch"), []byte("#define V 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.c"), []byte("int v = V;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args = []string{"-include", "plain.gch", "-c", "plain.c"}
	plan(true)
}

func TestEnvironmentAndAssembler(t *testing.T) {
	for _, kv := range []string{"LD_LIBRARY_PATH=/x", "GCC_EXTRA_DIAGNOSTIC_OUTPUT=fixits-v1", "LC_CTYPE=en_US.UTF-8"} {
		if _, err := Environment([]string{kv}); err == nil {
			t.Errorf("accepted %s", kv)
		}
	}
	if _, err := Environment([]string{"LANG=en_US.UTF-8", "LC_CTYPE=C.UTF-8"}); err != nil {
		t.Error(err)
	}
	dir := fixture(t, map[string]string{"tools/as": "#!/bin/sh\n"})
	if err := SystemAssembler([]string{"PATH=/usr/bin:/bin"}); err != nil {
		t.Error(err)
	}
	makeExecutable(t, dir+"/tools/as")
	if err := SystemAssembler([]string{"PATH=" + dir + "/tools:/usr/bin"}); err == nil || !strings.Contains(err.Error(), "assembler") {
		t.Error("used another assembler than GCC would:", err)
	}
}
