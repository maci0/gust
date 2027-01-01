package traditional

import (
	"bufio"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// MakeWorkerJobs applies only at the top level to ordinary build arguments.
// Decline other options rather than replacing a compact or inherited -j.
func MakeWorkerJobs(args []string, capacity int) int {
	if capacity <= 1 || inheritedMakeSettings() {
		return 0
	}
	for i := 0; i < len(args); i++ {
		name, _, assignment := strings.Cut(args[i], "=")
		switch name {
		case "-C", "-f", "--directory", "--file", "--makefile":
			if !assignment {
				i++
				if i >= len(args) {
					return 0
				}
			}
			continue
		}
		if strings.HasPrefix(name, "-") {
			return 0
		}
		switch strings.TrimRight(name, " :?+!") {
		case "MAKEFLAGS", "GNUMAKEFLAGS", "MFLAGS", "MAKELEVEL":
			if assignment {
				return 0
			}
		}
	}
	return capacity
}

func inheritedMakeSettings() bool {
	if level := os.Getenv("MAKELEVEL"); level != "" && level != "0" {
		return true
	}
	return os.Getenv("MAKEFLAGS") != "" || os.Getenv("GNUMAKEFLAGS") != "" || os.Getenv("MFLAGS") != ""
}

// CMakeWorkerJobs widens supported build graphs only when CMake and its
// native tool have no explicit parallelism or inherited jobserver.
func CMakeWorkerJobs(args []string, capacity, cpus int) int {
	if len(args) < 2 || args[0] != "--build" || strings.HasPrefix(args[1], "-") {
		return 0
	}
	if _, set := os.LookupEnv("CMAKE_BUILD_PARALLEL_LEVEL"); set || inheritedMakeSettings() {
		return 0
	}
	for _, arg := range args[2:] {
		if arg == "--" || strings.HasPrefix(arg, "-j") || arg == "--parallel" ||
			strings.HasPrefix(arg, "--parallel=") || arg == "--preset" || strings.HasPrefix(arg, "--preset=") {
			return 0
		}
	}
	cachePath := filepath.Join(args[1], "CMakeCache.txt")
	if info, err := os.Stat(cachePath); err != nil || !info.Mode().IsRegular() {
		return 0
	}
	cache, err := os.Open(cachePath)
	if err != nil {
		return 0
	}
	defer cache.Close()
	for lines := bufio.NewScanner(io.LimitReader(cache, 256<<10)); lines.Scan(); {
		if generator, ok := strings.CutPrefix(lines.Text(), "CMAKE_GENERATOR:INTERNAL="); ok {
			switch generator {
			case "Unix Makefiles":
				if capacity > 1 {
					return capacity
				}
			case "Ninja", "Ninja Multi-Config":
				if capacity > cpus+2 {
					return capacity
				}
			}
			break
		}
	}
	return 0
}

// BuildJobs is the number of compilers a tool can start at once. The second
// result is false for a command that only configures a build.
func BuildJobs(tool string, args []string, cpus int) (int, bool) {
	jobs, unlimited := 1, 0
	switch tool {
	case "ninja", "meson":
		jobs, unlimited = cpus+2, math.MaxInt
	case "scons":
		unlimited = math.MaxInt
	case "make":
		unlimited = math.MaxInt
		jobs = jobCount(strings.Fields(os.Getenv("MAKEFLAGS")), jobs, unlimited)
	case "makepkg", "dotnet", "msbuild", "turbo":
		return math.MaxInt, true // One package, project or task can start a parallel build.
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
