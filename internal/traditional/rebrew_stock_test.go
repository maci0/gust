package traditional

import (
	"path/filepath"
	"testing"
)

func TestStockRebrewCMakeEnv(t *testing.T) {
	f := setup(t)
	t.Setenv("PATH", f.bin)
	t.Setenv("PYTHONPATH", "explicit")
	t.Setenv("REBREW_ACTION_SOCKET", "stale")
	f.script("cmake", `
test "$REBREW_ACTION_SOCKET" = fresh
test "$PYTHONPATH" = explicit:adapter
`)
	opts := Options{RebrewActionSocket: "fresh", RebrewEnv: []string{"PYTHONPATH=explicit:adapter"}}
	if status := Run(t.Context(), "cmake", []string{"--build", filepath.Join(f.dir, "build")}, opts); status != 0 {
		t.Fatal(status)
	}
}
