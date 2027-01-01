package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gust/scripts/internal/zigcheck"
)

var includeBaseline = flag.String("c-include-baseline", "", "prior Gust executable for comparing local C include lookup")

func TestPortableIncludeOrder(t *testing.T) {
	if os.Getenv("GUST_TEST_ZIG") == "" || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("set GUST_TEST_ZIG on Linux x86-64")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	compiler, err := executable(os.Getenv("GUST_TEST_ZIG"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := configuration(false, "gust-1")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := zigcheck.Setup(root, compiler); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	s := suite{root: root, project: filepath.Join(root, "project"), gust: filepath.Join(root, "gust"), zig: compiler, cfg: cfg, out: &log}
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", s.gust, "../../cmd/gust")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(s.project, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("src/unit.c", "#include \"part/value.h\"\nint value(void) {return VALUE;}\n")
	write("early/unused.h", "#error unrelated\n")
	write("late/part/value.h", "#include <detail.h>\n")
	write("late/detail.h", "#define VALUE 1\n")
	args := []string{"build-obj", "--cache-dir", ".zig-cache", "src/unit.c", "-I", filepath.Join(s.project, "early"), "-Ilate",
		"-target", "aarch64-linux-musl", "-OReleaseSmall", "-fstrip", "-femit-bin=unit.o"}
	output := filepath.Join(s.project, "unit.o")
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(output)
		if err != nil || len(data) == 0 {
			t.Fatal("missing object", err)
		}
		if err := os.Remove(output); err != nil {
			t.Fatal(err)
		}
		return data
	}
	var previous []byte
	var key string
	for _, phase := range []string{"cold", "warm", "edit", "early", "sibling", "restore"} {
		switch phase {
		case "edit":
			write("late/detail.h", "#define VALUE 2\n")
		case "early":
			write("early/part/value.h", "#define VALUE 3\n")
		case "sibling":
			write("src/part/value.h", "#define VALUE 4\n")
		}
		if err := s.clean(); err != nil {
			t.Fatal(err)
		}
		env, err := s.environment("plain", false)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if out, err := s.command(ctx, env, s.zig, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		t.Logf("plain %s %s", phase, time.Since(start).Round(time.Millisecond))
		want := read()
		hit := phase == "warm" || phase == "restore"
		if bytes.Equal(previous, want) != hit {
			t.Fatalf("ineffective plain fixture at %s", phase)
		}
		if *includeBaseline != "" {
			old := s
			old.gust = *includeBaseline
			if err := s.clean(); err != nil {
				t.Fatal(err)
			}
			tr, err := old.invoke(ctx, "old-"+phase, "old", args...)
			if err != nil || tr.Summary.Hits+tr.Summary.Local != 1 || !bytes.Equal(read(), want) {
				t.Fatalf("baseline %s: %+v %v", phase, tr, err)
			}
		}
		if err := s.clean(); err != nil {
			t.Fatal(err)
		}
		tr, err := s.invoke(ctx, "c-"+phase, "candidate", args...)
		if err != nil || !bytes.Equal(read(), want) {
			t.Fatalf("candidate %s: %v", phase, err)
		}
		a := tr.Actions["unit"]
		if hit {
			if a.Event != "hit" || !a.Cached || key != a.Key || len(tr.Actions) != 1 || tr.Summary.Pass != 0 {
				t.Fatalf("expected one restore at %s: %+v", phase, tr)
			}
		} else if _, err := tr.solo("gust-1", "build-obj", "unit"); err != nil || a.Cached || a.Key == key {
			t.Fatalf("expected fresh worker action at %s: %+v %v", phase, tr, err)
		}
		previous, key = want, a.Key
	}
	t.Log(log.String())
}
