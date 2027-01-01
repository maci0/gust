package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func workerJobFixture(t *testing.T) *shellFixture {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native C and C++ workers run on Linux x86-64")
	}
	f := newShellFixture(t)
	// Keep the coordinator socket within the Linux Unix socket path limit,
	// even when the test's Go work directory has a long path.
	socketDir, err := os.MkdirTemp("/tmp", "gust-cmake-jobs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
	f.tmp = socketDir
	f.env = append(f.env, "TMPDIR="+socketDir)
	f.env = append(f.env, "GUST_WORKERS=gust-fixture", "GUST_LOCAL_JOBS=1", "GUST_WORKER_SLOTS=3")
	return f
}

func TestCMakeBuildWorkerJobBudget(t *testing.T) {
	f := workerJobFixture(t)
	build := filepath.Join(f.root, "build dir")
	if err := os.Mkdir(build, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(build, "CMakeCache.txt"),
		[]byte("CMAKE_GENERATOR:INTERNAL=Unix Makefiles\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.tool("cmake", `printf '%s\n' "${CMAKE_BUILD_PARALLEL_LEVEL-unset}"`)
	for _, tc := range []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"configured workers", []string{"cmake", "--build", build}, "", "4\n"},
		{"local", []string{"--local", "cmake", "--build", build}, "", "unset\n"},
		{"explicit jobs", []string{"cmake", "--build", build, "--parallel", "2"}, "", "unset\n"},
		{"native jobs", []string{"cmake", "--build", build, "--", "-j2"}, "", "unset\n"},
		{"environment jobs", []string{"cmake", "--build", build}, "CMAKE_BUILD_PARALLEL_LEVEL=7", "7\n"},
		{"explicit default", []string{"cmake", "--build", build}, "CMAKE_BUILD_PARALLEL_LEVEL=", "\n"},
		{"jobserver", []string{"cmake", "--build", build}, "MAKEFLAGS=--jobserver-auth=fifo:/tmp/jobs", "unset\n"},
		{"recursive Make recipe", []string{"cmake", "--build", build}, "MAKELEVEL=1", "unset\n"},
		{"preset", []string{"cmake", "--build", "--preset", "release"}, "", "unset\n"},
		{"configure", []string{"cmake", "-S", ".", "-B", build}, "", "unset\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := f.env
			defer func() { f.env = env }()
			if tc.env != "" {
				f.env = append(f.env, tc.env)
			}
			if got, diagnostics := f.run(0, tc.args...); got != tc.want {
				t.Fatalf("CMake parallel level %q, want %q: %s", got, tc.want, diagnostics)
			}
		})
	}
}

func TestMakeBuildWorkerJobBudget(t *testing.T) {
	f := workerJobFixture(t)
	f.tool("make", `printf '<%s> ' "$@"`)
	for _, tc := range []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"configured workers", []string{"make", "-C", "kernel tree", "O=output", "vmlinux"}, "", "<-j4> <-C> <kernel tree> <O=output> <vmlinux> "},
		{"explicit jobs", []string{"make", "-sj2", "all"}, "", "<-sj2> <all> "},
		{"explicit MAKEFLAGS", []string{"make", "MAKEFLAGS=-j1"}, "", "<MAKEFLAGS=-j1> "},
		{"dry run", []string{"make", "-n", "all"}, "", "<-n> <all> "},
		{"jobserver", []string{"make", "all"}, "MAKEFLAGS=--jobserver-auth=fifo:/tmp/jobs", "<all> "},
		{"recursive", []string{"make", "all"}, "MAKELEVEL=1", "<all> "},
		{"local", []string{"--local", "make", "all"}, "", "<all> "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := f.env
			defer func() { f.env = env }()
			if tc.env != "" {
				f.env = append(f.env, tc.env)
			}
			if got, diagnostics := f.run(0, tc.args...); got != tc.want {
				t.Fatalf("Make args %q, want %q: %s", got, tc.want, diagnostics)
			}
		})
	}
}
