package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gust/internal/cppcompile"
)

func gccFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("GCC workers require Linux amd64")
	}
	if _, err := cppcompile.Inspect(t.Context(), "/usr/bin/gcc", "c"); err != nil {
		t.Skip("unsupported GCC installation:", err)
	}
	if exec.CommandContext(t.Context(), "/usr/bin/bwrap", "--unshare-all", "--ro-bind", "/", "/", "/bin/true").Run() != nil {
		t.Skip("Bubblewrap user namespaces unavailable")
	}
	gust := filepath.Join(t.TempDir(), "gust")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", gust, "../../cmd/gust").CombinedOutput(); err != nil {
		t.Fatalf("build Gust: %v\n%s", err, out)
	}
	return gust
}

func TestGCCPrecompiledCMake(t *testing.T) {
	for _, name := range []string{"cmake", "ninja", "g++"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name, "is unavailable")
		}
	}
	if err := checkGenerator(t.Context(), gccFixture(t), "Ninja"); err != nil {
		t.Fatal(err)
	}
}

func TestGCCPrecompiledHeader(t *testing.T) {
	gust := gccFixture(t)
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := func(name string) string { return filepath.Join(root, name) }
	write := func(name, text string) { must(os.WriteFile(path(name), []byte(text), 0600)) }
	must(os.WriteFile(path("sortie"), []byte(workerStandIn), 0700))
	write("read.c", "#include \"val.h\"\n")
	const original = "const char value[] = __BASE_FILE__;\n"
	write("val.h", original)
	run := func(code int, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root, "PATH=/usr/bin:/bin", "LC_ALL=C", "CCACHE_DISABLE=1",
			"GUST_WORKERS=gust-gcc-fixture", "GUST_ROUTE=remote", "GUST_KEEPALIVE=off", "FIXTURE_ROOT=" + root,
			"GUST_CONFIG=" + path("workers.json"), "GUST_CACHE_DIR=" + path("cache"), "GUST_SORTIE=" + path("sortie")}
		log, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
			t.Fatalf("%v: want exit %d, got %v\n%s", args, code, err, log)
		}
		return string(log)
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(path(name))
		must(err)
		must(os.Remove(path(name)))
		return data
	}
	check := func(phase, route string, code int) []byte {
		t.Helper()
		args := []string{"gcc", "-Werror=invalid-pch", "-MMD", "-c", "read.c", "-o", "read.o"}
		plain := run(code, args...)
		var object, deps []byte
		if code == 0 {
			object, deps = read("read.o"), read("read.d")
		}
		log := run(code, append([]string{gust, "--trace=json"}, args...)...)
		trace, diagnostics, _ := strings.Cut(log, "\n")
		var e compilerEvent
		if json.Unmarshal([]byte(trace), &e) != nil || e.Name != "read.c" || e.Event != route ||
			route == "local" && !strings.Contains(e.Reason, "precompiled") || diagnostics != plain {
			t.Fatalf("%s: expected %s with diagnostics %q, got %s", phase, route, plain, log)
		}
		if code == 0 {
			gotObject, gotDeps := read("read.o"), read("read.d")
			if !bytes.Equal(object, gotObject) || !bytes.Equal(deps, gotDeps) {
				t.Fatalf("%s: object equal=%v, depfile %q, want %q", phase, bytes.Equal(object, gotObject), gotDeps, deps)
			}
		}
		return object
	}
	text := check("text", "remote", 0)
	pch := func() { run(0, "gcc", "-x", "c-header", "val.h", "-o", "val.h.gch") }
	pch()
	withPCH := check("new PCH over cached text", "local", 0)
	if bytes.Equal(text, withPCH) {
		t.Fatal("plain GCC did not distinguish the PCH from header text")
	}
	write("val.h", "const char value[] = \"edited\";\n")
	check("edited header with retained PCH", "local", 0)
	pch()
	if bytes.Equal(withPCH, check("regenerated PCH", "local", 0)) {
		t.Fatal("regenerating the PCH did not change the object")
	}
	write("val.h.gch", "invalid")
	check("invalid PCH", "local", 1)
	must(os.Remove(path("val.h.gch")))
	write("val.h", original)
	check("PCH removed", "hit", 0)
}
