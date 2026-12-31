package traditional

import (
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// BuildJobs is the number of compilers a tool can start at once. The second
// result is false for a command that only configures a build.
func BuildJobs(tool string, args []string, cpus int) (int, bool) {
	jobs, unlimited := 1, 0
	switch tool {
	case "ninja":
		jobs, unlimited = cpus+2, math.MaxInt
	case "make":
		unlimited = math.MaxInt
		jobs = jobCount(strings.Fields(os.Getenv("MAKEFLAGS")), jobs, unlimited)
	case "makepkg":
		return math.MaxInt, true // Its configuration and each PKGBUILD choose.
	case "cmake":
		if !slices.Contains(args, "--build") {
			return 0, false
		}
		// Ninja's own default is the larger one. Make then runs less.
		jobs, unlimited = cpus+2, math.MaxInt
		if n, err := strconv.Atoi(os.Getenv("CMAKE_BUILD_PARALLEL_LEVEL")); err == nil && n > 0 {
			jobs = n
		}
	}
	return jobCount(args, jobs, unlimited), true
}

func jobCount(args []string, jobs, unlimited int) int {
	for i, arg := range args {
		value, ok := strings.CutPrefix(arg, "-j")
		for _, long := range []string{"--parallel", "--jobs"} {
			if rest, found := strings.CutPrefix(arg, long); found && (rest == "" || rest[0] == '=') {
				value, ok = strings.TrimPrefix(rest, "="), true
			}
		}
		if !ok {
			continue
		}
		if value == "" && i+1 < len(args) {
			value = args[i+1]
		}
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			jobs = n
		} else {
			jobs = unlimited
		}
	}
	return jobs
}
