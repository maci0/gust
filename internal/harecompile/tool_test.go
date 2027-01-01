package harecompile

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gust/internal/store"
)

func TestBadBundle(t *testing.T) {
	for _, files := range [][]store.File{nil, {file("harec", nil)}, {file("libc.so.6", nil)}, {file("other", nil)}} {
		if (Bundle{files}).Check() == nil {
			t.Fatal(files)
		}
	}
	if _, err := Inspect(t.Context(), nil); err == nil {
		t.Fatal("missing compiler")
	}
	if addLibraries(nil, []byte("not a dependency")) == nil || addLibraries(nil, []byte(t.TempDir()+" (0x1)")) == nil {
		t.Fatal("unsafe libraries")
	}
	tool := &Tools{stamps: map[string]fs.FileInfo{}}
	dir := t.TempDir()
	for _, path := range []string{dir, dir + "/absent"} {
		if tool.describe(map[string]string{"harec": path}) == nil {
			t.Fatal(path)
		}
	}
}

func TestInspect(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux amd64 only")
	}
	if _, err := os.Stat(loader); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	paths := map[string]string{"harec": dir + "/tool", "qbe": dir + "/tool"}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip(err)
	}
	source := write(t, dir+"/tool.c", "#include <stdio.h>\nint main(void){puts(\"harec 0.26.3\\namd64_sysv\");}\n")
	build := exec.CommandContext(t.Context(), cc, "-o", dir+"/tool", source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Inspect(canceled, paths); err == nil {
		t.Fatal("canceled")
	}
	if _, err := Inspect(t.Context(), map[string]string{"harec": "/usr/bin/true", "qbe": "/usr/bin/false"}); err == nil {
		t.Fatal("foreign tools")
	}
	tool, err := Inspect(t.Context(), paths)
	if err != nil {
		t.Fatal(err)
	}
	original := tool.Key()
	if len(tool.Files) != 4 || !store.ValidHash(original) || tool.Verify() != nil {
		t.Fatal("incomplete toolchain")
	}
	if err := os.Chmod(dir+"/tool", 0600); err != nil {
		t.Fatal(err)
	}
	if tool.Verify() == nil {
		t.Fatal("changed tool")
	}
	if _, err := Inspect(t.Context(), paths); err == nil {
		t.Fatal("accepted non-executable compiler")
	}
	tool.Files[0].Hash = store.Sum(nil)
	if original == tool.Key() {
		t.Fatal("stale tool fingerprint")
	}
}

func TestWorkerCommand(t *testing.T) {
	s := testStore(t)
	args, env := fixture(t)
	a := plan(t, s, testID, "harec", args, env).Action
	cmd := a.command("/tools", "/input", "/output")
	if !slices.Contains(cmd, "HARE_TD_z::two") || !slices.Contains(cmd, "123") || !slices.Contains(cmd, "/src/b.ha") ||
		strings.Contains(strings.Join(cmd, ":"), "secret") {
		t.Fatal(cmd)
	}
	a.Stage = "qbe"
	if !slices.Contains(a.command("", "", ""), "/tools/qbe") {
		t.Fatal("missing backend")
	}
	var d time.Duration
	for _, bad := range []*store.Store{{Dir: filepath.Join(t.TempDir(), "missing")}, s} {
		if _, err := a.Compile(t.Context(), "/missing", bad, &d); err == nil {
			t.Fatal("missing input")
		}
	}
	a.Files = []store.File{file("input.ssa", nil)}
	if err := s.Put(a.Files[0], strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Compile(t.Context(), "/missing", s, &d); err == nil {
		t.Fatal("missing compiler")
	}
	var n messageCount
	_, _ = n.Write([]byte("error"))
	if n != 5 {
		t.Fatal(n)
	}
}
