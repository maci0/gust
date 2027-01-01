package zigcheck

import (
	"strings"
	"testing"
)

func TestFixtureExcludesHeaderSearchPaths(t *testing.T) {
	t.Setenv("CPATH", "extra")
	t.Setenv("C_INCLUDE_PATH", "more")
	c, err := Configuration(false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		env, err := Environment(t.TempDir(), "zig", "", "cache", c, live, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range env {
			if strings.HasPrefix(v, "CPATH=") || strings.HasPrefix(v, "C_INCLUDE_PATH=") {
				t.Fatal("fixture inherited header search paths")
			}
		}
	}
}
