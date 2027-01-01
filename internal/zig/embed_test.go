package zig

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/store"
)

func TestJoinedEmbedSyntax(t *testing.T) {
	for _, expression := range []string{
		`"café "++"data.txt"`,
		`"" ++ "ca" ++ "fé " ++ "data" ++ ".txt" ++ "",`,
		"\"café \" // before\n ++ // after\n \"data.txt\", // trailing\n",
	} {
		var got []dependency
		src := "@embedFile(" + expression + ") @import(\"next.zig\")"
		err := imports([]byte(src), func(d dependency) error { got = append(got, d); return nil })
		want := []dependency{{path: "café data.txt", joined: true}, {path: "next.zig", source: true}}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %+v, %v", expression, got, err)
		}
	}
	for _, src := range []string{
		`@import("a" ++ ".zig")`, `@embedFile(name ++ ".txt")`, `@embedFile("a" ++ name)`,
		`@embedFile("a" ++ getPath())`, `@embedFile(("a" ++ "b"))`, `@embedFile("a" ++ ("b"))`,
		`@embedFile("a" ++ "b" ++ name)`, `@embedFile("a" ++ "b" ** 2)`, `@embedFile("a" ++ "b", "c")`,
		`@embedFile("a" ++`, `@embedFile("a" ++ "b)`, `@embedFile("a" ++ "b",`,
		`@embedFile("a\x2f" ++ "b")`, `@embedFile("a" ++ "\u{62}")`, "@embedFile(\"a\" ++ \"\xff\")",
		`@embedFile("/" ++ "absolute")`, `@embedFile("a/" ++ "../b")`, `@embedFile("a" ++ ".key")`,
		`@embedFile("." ++ "env")`, `@embedFile("a/." ++ "git/config")`, `@embedFile("" ++ "")`,
	} {
		err := imports([]byte(src), func(d dependency) error { t.Fatalf("%s visited %+v", src, d); return nil })
		if err == nil {
			t.Error("accepted", src)
		}
	}
}

func TestJoinedEmbedIdentity(t *testing.T) {
	dir := scratch(t)
	const name = "src/inputs/café data.zig"
	const source = `export fn value() u8 { return @embedFile("inputs/" ++ "café " ++ "data.zig")[0]; }`
	put(t, dir, "src/main.zig", source)
	put(t, dir, name, `A@import("not-a-source.zig")`)
	put(t, dir, "src/inputs/other.zig", "unrelated")
	tool := Tool{Version: "0.17.1", Target: "x86_64-linux-musl", CPU: "baseline"}
	var shared Sources
	plan := func() (Plan, error) {
		return shared.Plan(tool, "zig", dir, []string{"build-obj", "src/main.zig"}, false)
	}
	p, err := plan()
	if err != nil || !p.EmbedConcat || len(p.Files) != 2 || p.Files[0].Path != name || p.Files[1].Path != "src/main.zig" {
		t.Fatalf("unexpected manifest %+v, %v", p, err)
	}
	original := p.Action
	original.EmbedConcat = false
	data, err := json.Marshal(original)
	if err != nil || bytes.Contains(data, []byte("EmbedConcat")) || original.Key() == p.Key() {
		t.Fatal("concat grammar must affect only new action keys", err)
	}
	worker := scratch(t)
	for _, file := range p.Files {
		data, err := os.ReadFile(filepath.Join(dir, file.Path))
		if err != nil || store.Sum(data) != file.Hash {
			t.Fatal(file.Path, err)
		}
		put(t, worker, file.Path, string(data))
	}
	replanned, err := PlanWorker(tool, original, worker)
	if err != nil || !replanned.EmbedConcat || replanned.Key() != p.Key() {
		t.Fatal("worker did not independently identify the expression", err)
	}
	path := filepath.Join(dir, name)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, name, `B@import("not-a-source.zig")`)
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	edit, err := plan()
	if err != nil || edit.Key() == p.Key() || edit.Files[0].Size != p.Files[0].Size || p.VerifySources(dir) == nil {
		t.Fatal("same-size edit with restored mtime escaped detection", err)
	}
	put(t, dir, "src/main.zig", strings.Replace(source, `"café " ++ "data.zig"`, `"café data.zig"`, 1))
	if next, err := plan(); err != nil || next.Key() == edit.Key() {
		t.Fatal("lost an edit to the expression", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := plan(); err == nil {
		t.Fatal("accepted missing embed")
	}
	if err := os.Symlink("other.zig", path); err != nil {
		t.Fatal(err)
	}
	if _, err := plan(); err == nil {
		t.Fatal("accepted symlinked embed")
	}
}
