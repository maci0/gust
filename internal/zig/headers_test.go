package zig

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gust/internal/store"
)

func TestForeignNotesKeyMigration(t *testing.T) {
	p := Plan{Action: Action{Args: []string{"build-obj", "test.c"}}, Foreign: &Foreign{}}
	payload, err := json.Marshal(struct {
		Action
		Host, Dir string
	}{p.Action, "", ""})
	if err != nil {
		t.Fatal(err)
	}
	if old := store.Sum(append([]byte("gust-zig-foreign-v2\x00"), payload...)); p.Key() == old {
		t.Fatal("old notes could miss a shadow beside a macro use")
	}
	p.Foreign = nil
	if p.Key() != p.Action.Key() {
		t.Fatal("unrelated key changed")
	}
}

func TestHeaderOperands(t *testing.T) {
	dir := scratch(t)
	log := filepath.Join(dir, "ordinary.log")
	put(t, dir, "ordinary.log", "unrelated")
	put(t, dir, "src/a.c", "#include <config.h>\n# include /* comment */ HEADER\n#include FLAG\n"+
		"#if 1 < 2 && __has_include(\"maybe.h\") && 3 > 2\n#endif\n")
	put(t, dir, "one/config.h", fmt.Sprintf("#define PATH_LOG %q\n", log)+
		"#define HEADER \\\n \"real.h\" /* continued */\n"+
		"/*\n#include \"comment.h\"\n*/\n"+
		"// #include \"line.h\"\n"+
		"const char *s = \"100%%\";\n"+
		"#define VERSION \"release.h\"\n"+
		"#define MARKER \"/*\"\n")
	put(t, dir, "two/real.h", "")
	put(t, dir, "two/flag.h", "")
	p, err := foreignPlan(t, dir, "build-obj", "-Ione", "-Itwo", "-cflags", "-D", "FLAG=\"flag.h\"", "--", "src/a.c")
	if err != nil {
		t.Fatal(err)
	}
	p.Foreign.Search = p.Foreign.Search[:2]
	facts, err := observed(t, p, "", "src/a.c", "two/real.h", "one/config.h", "two/flag.h")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range facts {
		if !slices.Contains([]string{"a.c", "config.h", "real.h", "flag.h", "maybe.h"}, filepath.Base(f.Path)) {
			t.Errorf("ordinary string reached the filesystem: %s", f.Path)
		}
	}
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result := store.Result{Files: []store.File{{Path: "test.o", Hash: store.Sum(nil)}}}
	if err := p.Remember(s, facts, result); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "ordinary.log", "changed")
	for _, name := range []string{"src/real.h", "one/real.h", "src/flag.h", "one/flag.h", "src/maybe.h", "two/maybe.h"} {
		if _, hit := p.Recall(s); !hit {
			t.Fatalf("unexpected miss before adding %s", name)
		}
		put(t, dir, name, "shadow")
		if _, hit := p.Recall(s); hit {
			t.Errorf("missed new header %s", name)
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	put(t, dir, "two/real.h", "edited")
	if _, hit := p.Recall(s); hit {
		t.Error("reused an edited header")
	}
}

func TestHeaderDirectives(t *testing.T) {
	o := observer{names: map[string]map[string]bool{}, macros: map[string]string{}}
	source := "\xef\xbb\xbf#/*x*/include_next <next.h>\r\n#import \"import.h\"\n#embed \"resource.bin\"\n" +
		"/* ignored */ # include /*multi\nline*/ \"real.h\"\n" +
		"#if 1 < 2 && 3 > 2\n#endif\n" +
		"int x = 10 / 5; char y = '\\''; char *m = \"\\\" //\";\n" +
		"#if defined(__has_include_next) && __has_include_next(<maybe.h>) && __has_embed(\"other.bin\")\n#endif\n" +
		"#include \"windows\\sample.h\"\n// #include \"absent\""
	if err := o.directives([]byte(source), "src", false); err != nil {
		t.Fatal(err)
	}
	want := []string{"next.h", "import.h", "resource.bin", "real.h", "maybe.h", "other.bin", "windows\\sample.h"}
	for _, name := range want {
		if !o.names[name]["src"] {
			t.Errorf("missed %s", name)
		}
	}
	if len(o.names) != len(want) {
		t.Fatalf("extra names: %v", o.names)
	}
}

func TestUncertainHeaderOperands(t *testing.T) {
	dir := scratch(t)
	p, err := foreignPlan(t, dir, "build-obj", "-cflags", "-DCMD=\"flag.h\"", "--", "a.c")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		"#include UNKNOWN",
		"#define CMD \"other.h\"\n#include CMD",
		"#define PATH <file.h>\n#include PATH",
		"#define NAME(x) #x\n#include NAME(test.h)",
		"#define NAME \"a\" \"b\"\n#include NAME",
		"#define ALIAS __has_include\n#if ALIAS(\"file\")",
		"#define CALL(op) op\n#if CALL(__has_include)(\"maybe.h\")",
		"#define CAT(a,b) a ## b\n#if CAT(__has_,include)(\"probe.h\")\n#endif",
		"#define CAT(a,b) a%:%:b\n#define ALIAS CAT\n#elif ALIAS(__has_,embed)(\"probe.bin\")",
		"#if __has_include/*x*/(CMD)",
		"#if __has_embed(<not/*comment*/gone>)",
		"#include \"invalid\x00.h\"",
		"#define BEFORE 1\r#include \"missed.h\"",
		"#include \"\xff\"",
		"#include <a/*b*/c.h>",
		"#include \"" + strings.Repeat("h", 256) + "\"",
		"/* missing end",
		"??=include \"trigraph.h\"",
		"%:include \"digraph.h\"",
		"const char *raw = R\"(unparsed)\";",
	} {
		put(t, dir, "a.c", source)
		if _, err := observed(t, p, "", "a.c"); err == nil {
			t.Errorf("trusted %q", source)
		}
	}
}

func TestMacroBudget(t *testing.T) {
	o := observer{definitions: maxFacts - 1, macros: map[string]string{}}
	if err := o.directives([]byte("#define SAME 1\n#define SAME 1\n"), "src", false); err == nil {
		t.Fatal("accepted too many macros")
	}
	o = observer{macroBytes: 64 << 20}
	if err := o.directives([]byte("#if FLAG"), "src", false); err == nil {
		t.Fatal("accepted oversized preprocessor input")
	}
}

func TestConditionExpansions(t *testing.T) {
	o := observer{macros: map[string]string{}}
	if err := o.directives([]byte("#if A && B || C\n#endif"), "src", false); err != nil {
		t.Fatal(err)
	}
	if err := o.directives([]byte("#define A B\n#define B A\n#define C 1\n#define CAT(a,b) a##b\n#if CAT(A,B)\n#endif"), "system", true); err != nil {
		t.Fatal(err)
	}
	if o.pastedCondition() {
		t.Fatal("unrelated paste or expansion cycle disabled caching")
	}
	o.define("C", "CAT")
	if !o.pastedCondition() {
		t.Fatal("missed a condition using a helper from a later header")
	}
}

func BenchmarkHeaderNotes(b *testing.B) {
	for _, count := range []int{0, 128} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			dir := b.TempDir()
			var source strings.Builder
			source.WriteString("#define HEADER \"config.h\"\n#include HEADER\n")
			for i := range count {
				fmt.Fprintf(&source, "#define LOG_%d \"ordinary/%d.log\"\n", i, i)
			}
			for path, data := range map[string]string{"test.c": source.String(), "config.h": "#define VALUE 1\n"} {
				if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
					b.Fatal(err)
				}
			}
			p := Plan{Dir: dir, Cache: filepath.Join(dir, "cache"), Foreign: &Foreign{Search: []string{filepath.Join(dir, "one"), filepath.Join(dir, "two")}}}
			report := Report{Inputs: []string{"\x01test.c", "\x01config.h"}}
			start := time.Now().Add(time.Hour)
			b.ReportAllocs()
			var count int
			for b.Loop() {
				facts, err := p.Observe(Tool{Lib: "/zig/lib"}, report, nil, start, nil)
				if err != nil {
					b.Fatal(err)
				}
				count = len(facts)
			}
			b.ReportMetric(float64(count), "facts/op")
		})
	}
}
