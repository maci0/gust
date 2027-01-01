package traditional

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFilteredTaskShims(t *testing.T) {
	f := setup(t)
	f.toolchain("gcc", "ccache", "cmake")
	f.script("launcher", `printf 'socket=%s ' "$GUST_INTERNAL_CPP_SOCKET"
unset GUST_INTERNAL_CPP_SOCKET
exec "$@"`)
	t.Setenv("PATH", f.bin)
	t.Setenv("TMPDIR", f.tmp)
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-ec", `
test -z "${GUST_INTERNAL_CPP_SOCKET-}"
gcc "one arg" -c main.c
ccache gcc -c other.c
cmake --build project
test -z "${GUST_INTERNAL_CPP_SOCKET-}"`)
	dir, err := TaskShims(cmd, filepath.Join(f.bin, "launcher"), "socket with 'quote'")
	if err != nil || dir == "" || cmd.Env != nil {
		t.Fatalf("task aliases changed the outer environment: %q, %v", dir, err)
	}
	defer os.RemoveAll(dir)
	cmd.Env = []string{"PATH=" + dir + ":" + f.bin}
	out, err := cmd.CombinedOutput()
	want := "socket=socket with 'quote' gcc <one arg> <-c> <main.c>\nccache[unset] gcc <-c> <other.c>\ncmake <--build> <project>\n"
	if err != nil || string(out) != want {
		t.Fatalf("filtered execution: %v\n%s", err, out)
	}
	ordinary := exec.CommandContext(t.Context(), "/bin/sh")
	other, err := PrepareCompilerShims(ordinary, Options{Local: true})
	if err != nil || other == "" {
		t.Fatalf("ordinary compiler aliases missing: %v", err)
	}
	defer os.RemoveAll(other)
}
