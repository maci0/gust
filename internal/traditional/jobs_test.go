package traditional

import (
	"math"
	"strings"
	"testing"
)

func TestBuildJobs(t *testing.T) {
	for _, c := range []struct {
		command, env string
		jobs         int
		build        bool
	}{
		{"ninja", "", 10, true}, {"ninja -C out -j 40", "", 40, true}, {"ninja -j0", "", math.MaxInt, true},
		{"make", "", 1, true}, {"make -j", "", math.MaxInt, true}, {"make -j12 all", "", 12, true}, {"make --jobs=7", "", 7, true},
		{"make", "MAKEFLAGS=-j30", 30, true}, {"make -j2", "MAKEFLAGS=-j30", 2, true},
		{"cmake -S . -B out", "", 0, false}, {"cmake --build out", "", 10, true}, {"cmake --build out --parallel 64", "", 64, true},
		{"cmake --build out", "CMAKE_BUILD_PARALLEL_LEVEL=50", 50, true}, {"cc -c a.c", "", 1, true}, {"makepkg -sf", "", math.MaxInt, true},
		{"turbo run build --concurrency=1 -- -j1", "", math.MaxInt, true},
	} {
		t.Setenv("MAKEFLAGS", "")
		t.Setenv("CMAKE_BUILD_PARALLEL_LEVEL", "")
		if name, value, ok := strings.Cut(c.env, "="); ok {
			t.Setenv(name, value)
		}
		words := strings.Fields(c.command)
		if jobs, build := BuildJobs(words[0], words[1:], 8); jobs != c.jobs || build != c.build {
			t.Errorf("%s with %s: %d, %v", c.command, c.env, jobs, build)
		}
	}
}
