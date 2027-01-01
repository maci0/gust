package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const patch = `diff --git a/test.go b/test.go
--- a/test.go
+++ b/test.go
@@ -2 +2 @@
-ignored
+++ b/fake.go
@@ -4 +4 @@
@@ -7 +7,2 @@
diff --git a/other.go b/other.go
--- a/other.go
+++ "b/other.go"
@@ -1,5 +0,0 @@
`

func TestChangedBlocks(t *testing.T) {
	files, err := changed([]byte(patch))
	if err != nil || len(files) != 2 || !slices.Equal(files["test.go"].changes, []span{{2, 2}, {4, 4}, {7, 8}}) {
		t.Fatal(files, err)
	}
	if err := files.read(strings.NewReader(`mode: atomic
gust/test.go:1.1,4.10 3 5
gust/test.go:5.2,6.3 1 0
gust/test.go:7.2,7.2 0 0
gust/test.go:8.2,9.2 1 0
gust/test.go:11.3,13.4 7 0
gust/elsewhere.go:1.2,3.5 10 0
`)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := files.report(&out, true); err == nil {
		t.Fatal("missed block passed")
	}
	if !strings.Contains(out.String(), "75.00%") || !strings.Contains(out.String(), "test.go:8.2-9.2") || strings.Contains(out.String(), "other.go") {
		t.Fatal(out.String())
	}
	if err := files.report(io.Discard, false); err != nil {
		t.Fatal(err)
	}
}

func TestCrossPackageProfiles(t *testing.T) {
	f := change{"x.go": {changes: []span{{2, 4}}}}
	err := f.read(strings.NewReader(`mode: atomic
gust/x.go:4.1,4.2 1 0
gust/x.go:2.1,2.4 2 0
gust/x.go:2.6,2.7 1 0
gust/x.go:2.1,2.4 2 1
gust/x.go:2.1,2.4 2 0
gust/x.go:4.1,4.2 1 0
`))
	if err != nil || f["x.go"].total != 4 || f["x.go"].hits != 2 {
		t.Fatal(err, f["x.go"])
	}
	var out bytes.Buffer
	if err := f.report(&out, false); err != nil || !strings.Contains(out.String(), "x.go:2.6-2.7") || strings.Index(out.String(), "x.go:2.6") > strings.Index(out.String(), "x.go:4.1") {
		t.Fatal(err, out.String())
	}
	if f.read(strings.NewReader("mode: atomic\ngust/x.go:2.1,2.4 3 1\n")) == nil {
		t.Fatal("accepted conflicting profiles")
	}
}

func TestMalformedInput(t *testing.T) {
	for _, data := range []string{"@@ bad", "diff --git a/x b/x\n+++ bad", "diff --git a/x b/x\n+++ \"bad", patch + "@@ -8 +99999999999999999999999 @@", "Binary files a/x and b/x differ"} {
		if _, err := changed([]byte(data)); err == nil {
			t.Errorf("accepted diff %q", data)
		}
	}
	for _, data := range []string{
		"mode: bad", "mode: count\nbroken", "mode: set\ngust/x.go:9.5,3.1 4 0",
		"mode: set\ngust/x.go:9.5", "mode: set\ngust/x.go:9.5,9.6 1 bad",
		"mode: count\ngust/x.go:10.2,10.1 1 1",
	} {
		if err := (change{"x.go": {}}).read(strings.NewReader(data)); err == nil {
			t.Errorf("accepted profile %q", data)
		}
	}
}

func TestCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Env = []string{"HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH")}
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	git("init", "-q")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-qm", "base")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Clean(name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package p\nfunc work(){}\n")
	write("a_test.go", "ignored\n")
	write("b.go", "package p\n")
	git("add", "a.go", "a_test.go", "b.go")
	args := []string{"--base", "HEAD", "--require-full", "profile"}
	write("profile", "mode: set\ngust/a.go:2.1,2.4 1 1\n")
	var out bytes.Buffer
	if err := run(args, &out); err == nil || !strings.Contains(out.String(), "no profile") {
		t.Fatal(err, out.String())
	}
	write("profile", "mode: set\ngust/a.go:2.1,2.4 1 1\ngust/b.go:1.1,1.1 0 0\n")
	out.Reset()
	if err := run(args, &out); err != nil || !strings.Contains(out.String(), "100.00%") || !strings.Contains(out.String(), "no statements") {
		t.Fatal(err, out.String())
	}
	for _, a := range [][]string{nil, {"--help"}, {"missing"}, {"--base", "missing", "profile"}, {"--base=-v", "profile"}} {
		if err := run(a, io.Discard); err == nil {
			t.Fatalf("accepted %q", a)
		}
	}
	write("profile", "broken")
	if err := run(args, io.Discard); err == nil {
		t.Fatal("accepted malformed profile")
	}
	write("b.go", "\x00binary")
	if err := run(args, io.Discard); err == nil || !strings.Contains(err.Error(), "binary Go source") {
		t.Fatal(err)
	}
}

func TestInvalidCLI(t *testing.T) {
	if os.Getenv("GUST_TEST_CHANGECHECK_HELPER") == "1" {
		os.Args = []string{"changecheck"}
		main()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestInvalidCLI$")
	cmd.Env = append(os.Environ(), "GUST_TEST_CHANGECHECK_HELPER=1")
	b, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 1 || !bytes.Contains(b, []byte("expected a base revision")) {
		t.Fatalf("%s %v", b, err)
	}
}

func BenchmarkProfile(b *testing.B) {
	raw := []byte("mode: atomic\n" + strings.Repeat("gust/internal/other.go:12.1,15.4 3 0\n", 12000) + "gust/changed.go:2.1,4.5 3 2\n")
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		f := change{"changed.go": {changes: []span{{2, 3}}}}
		if err := f.read(bytes.NewReader(raw)); err != nil || f["changed.go"].hits != 3 {
			b.Fatal(err)
		}
	}
}
