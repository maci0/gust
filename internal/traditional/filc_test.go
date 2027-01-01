package traditional

import (
	"path/filepath"
	"testing"
)

func TestFilCLauncher(t *testing.T) {
	f := setup(t)
	f.toolchain("filcc", "fil++", "gcc", "ccache")
	f.script("worker", `printf 'worker '; exec "$@"`)
	f.script("make", `filcc -c "a b.c"
fil++ -c unit.cpp
gcc -c unit.c`)
	want := "filcc <-c> <a b.c>\nfil++ <-c> <unit.cpp>\nccache[unset] gcc <-c> <unit.c>\n"
	if out, diag := f.run(0, "make"); out != want || diag != "" {
		t.Fatal(out, diag)
	}
	for _, key := range []string{"TEST_FILC_LAUNCHER", "TEST_CPP_LAUNCHER"} {
		f.env = append(f.env, key+"="+filepath.Join(f.bin, "worker"))
		gcc := "ccache[unset] "
		if key == "TEST_CPP_LAUNCHER" {
			gcc = "worker "
		}
		want = "worker filcc <-c> <a b.c>\nworker fil++ <-c> <unit.cpp>\n" + gcc + "gcc <-c> <unit.c>\n"
		if out, diag := f.run(0, "make"); out != want || diag != "" {
			t.Fatal(out, diag)
		}
		if out, diag := f.run(0, "filcc", "-c", "a b.c"); out != "worker filcc <-c> <a b.c>\n" || diag != "" {
			t.Fatal(out, diag)
		}
		f.env = f.env[:len(f.env)-1]
	}
	f.env = append(f.env, "BYPASS=1")
	if out, diag := f.run(0, "fil++", "--version"); out != "fil++ <--version>\n" || diag != "" {
		t.Fatal(out, diag)
	}
}
