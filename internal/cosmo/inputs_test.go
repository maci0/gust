package cosmo

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/store"
)

// project compiles with the system's GCC behind the layout of a Cosmopolitan
// toolchain, so that its real preprocessor decides which files a result needs.
type project struct {
	t    *testing.T
	dir  string
	root string
	s    *store.Store
}

func newProject(t *testing.T) *project {
	t.Helper()
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(top, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	p := &project{t: t, dir: filepath.Join(top, "project"), root: filepath.Join(top, "cosmo"), s: s}
	// The compiler of both architectures is the same here. Only the calls count.
	leg := "#!/bin/sh\nexec " + gcc + " \"$@\"\n"
	driver := `#!/bin/sh
set -e
out=; dep=; previous=
for arg; do
  case $previous in -o) out=$arg ;; esac
  previous=$arg
done
mkdir -p "$(dirname "$out")/.aarch64" 2>/dev/null || true
root=${0%/bin/*}
` + gcc + ` -nostdinc -isystem "$root/include" "$@"
if test -n "$HOOK"; then sh -c "$HOOK"; fi
cp "$out" "$(dirname "$out")/.aarch64/$(basename "$out")"
`
	for name, text := range map[string]string{
		"bin/cosmocc": driver, "bin/x86_64-linux-cosmo-gcc": leg, "bin/aarch64-linux-cosmo-gcc": leg,
		"bin/fixupobj": leg, "bin/tlscc": leg, "bin/mktemper": leg,
		"libexec/gcc/x86_64-linux-cosmo/1/cc1": "x", "libexec/gcc/aarch64-linux-cosmo/1/cc1": "a",
		"include/libc/integral/normalize.inc": "\n",
	} {
		p.put(filepath.Join(p.root, name), text)
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *project) put(path, text string) {
	p.t.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.dir, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		p.t.Fatal(err)
	}
}

func (p *project) remove(path string) {
	p.t.Helper()
	if err := os.Remove(filepath.Join(p.dir, path)); err != nil {
		p.t.Fatal(err)
	}
}

// compile returns the event and the value that the object contains.
func (p *project) compile(env []string, flags ...string) (string, int, string) {
	p.t.Helper()
	var out, errs bytes.Buffer
	args := append(flags, "-c", "-o", "a.o", "a.c")
	env = append([]string{"PATH=/usr/bin:/bin", "LC_ALL=C"}, env...)
	code, got := Run(p.t.Context(), p.s, p.dir, filepath.Join(p.root, "bin", "cosmocc"), args, env, nil, &out, &errs)
	if code != 0 {
		return got.Event, code, ""
	}
	data, err := os.ReadFile(filepath.Join(p.dir, "a.o"))
	if err != nil {
		p.t.Fatal(err)
	}
	for _, word := range []string{"FIRST", "SECOND"} {
		if bytes.Contains(data, []byte(word+"-VALUE")) {
			return got.Event, 0, word
		}
	}
	p.t.Fatalf("the object contains no value: %s%s", out.String(), errs.String())
	return "", 0, ""
}

func (p *project) expect(what, event, value string, flags ...string) {
	p.t.Helper()
	if got, code, found := p.compile(nil, flags...); got != event || code != 0 || found != value {
		p.t.Errorf("%s: %s %q exit %d, expected %s %q", what, got, found, code, event, value)
	}
}

const (
	first  = "const char v[] = \"FIRST-VALUE\";\n"
	second = "const char v[] = \"SECOND-VALUE\";\n"
)

func TestCacheNeverServesAnotherInput(t *testing.T) {
	t.Run("only tested for", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "#if __has_include(\"opt.h\")\n"+second+"#else\n"+first+"#endif\n")
		p.expect("without", "pass", "FIRST")
		p.put("opt.h", "")
		p.expect("with", "pass", "SECOND")
	})
	t.Run("read by the assembler", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "__asm__(\".section .rodata\\n.incbin \\\"data\\\"\\n.text\");\n")
		p.put("data", "FIRST-VALUE")
		p.expect("before", "pass", "FIRST")
		p.put("data", "SECOND-VALUE")
		p.expect("after", "pass", "SECOND")
	})
	t.Run("option that defines a macro", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "#ifdef __SSP_STRONG__\n#include \"s.h\"\n#else\n"+first+"#endif\n")
		p.put("s.h", first)
		p.expect("before", "local", "FIRST", "-fstack-protector-strong")
		p.expect("again", "hit", "FIRST", "-fstack-protector-strong")
		p.put("s.h", second)
		p.expect("after", "local", "SECOND", "-fstack-protector-strong")
	})
	t.Run("project beside the toolchain", func(t *testing.T) {
		p := newProject(t)
		p.dir = filepath.Join(p.root, "work")
		p.put("a.c", first+"const char *t = __TIME__;\n")
		p.expect("clock", "pass", "FIRST")
		p.expect("clock again", "pass", "FIRST")
	})
	t.Run("parent of a link", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "#include <h.h>\n")
		p.put("inc/h.h", first)
		p.put("far/inc/h.h", first)
		p.put("far/deep/x", "")
		if err := os.Symlink("far/deep", filepath.Join(p.dir, "link")); err != nil {
			t.Fatal(err)
		}
		p.expect("before", "local", "FIRST", "-Ilink/../inc")
		p.put("far/inc/h.h", second)
		p.expect("after", "local", "SECOND", "-Ilink/../inc")
	})
	t.Run("header that appears during the compile", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "#include <h.h>\n")
		p.put("i1/x", "")
		p.put("i2/h.h", first)
		header := filepath.Join(p.dir, "i1/h.h")
		hook := "printf '%s' '" + strings.TrimSpace(second) + "' > " + header
		if got, _, _ := p.compile([]string{"HOOK=" + hook}, "-Ii1", "-Ii2"); got != "local" {
			t.Fatal(got)
		}
		p.remove("i1/h.h")
		p.expect("after it is gone", "local", "FIRST", "-Ii1", "-Ii2")
	})
	t.Run("program that only a shell can start", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", "#include \"h.h\"\n")
		p.put("h.h", first)
		for _, name := range []string{"bin/x86_64-linux-cosmo-gcc", "bin/aarch64-linux-cosmo-gcc"} {
			path := filepath.Join(p.root, name)
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			p.put(path, strings.TrimPrefix(string(text), "#!/bin/sh\n"))
		}
		p.expect("before", "local", "FIRST")
		p.expect("again", "hit", "FIRST")
		p.put("h.h", second)
		p.expect("after", "local", "SECOND")
	})
	t.Run("C++ compiler behind a C driver", func(t *testing.T) {
		p := newProject(t)
		p.put("a.c", first)
		p.put(filepath.Join(p.root, "libexec/gcc/x86_64-linux-cosmo/1/cc1plus"), "one")
		p.expect("before", "local", "FIRST")
		p.put(filepath.Join(p.root, "libexec/gcc/x86_64-linux-cosmo/1/cc1plus"), "another")
		p.expect("after", "local", "FIRST")
	})
}

func TestCacheKeepsFailuresAndFiles(t *testing.T) {
	p := newProject(t)
	p.put("a.c", first)
	p.expect("before", "local", "FIRST")
	var out bytes.Buffer
	args := []string{"-c", "-o", "missing/a.o", "a.c"}
	for range 2 {
		code, got := Run(t.Context(), p.s, p.dir, filepath.Join(p.root, "bin", "cosmocc"), args, []string{"PATH=/usr/bin:/bin"}, nil, &out, &out)
		if got.Event != "pass" {
			t.Errorf("a missing directory was handled as %s, exit %d", got.Event, code)
		}
		_ = os.RemoveAll(filepath.Join(p.dir, "missing"))
	}
	fat, _ := Identify("cosmocc")
	for _, flag := range []string{"-fdiagnostics-format=sarif-file", "-fsyntax-only", "-fdiagnostics-add-output=sarif"} {
		if _, err := Parse(fat, "/work", []string{"-c", flag, "a.c"}, nil); err == nil {
			t.Errorf("accepted %s, which changes the output files", flag)
		}
	}
}
