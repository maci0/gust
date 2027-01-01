package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestBuildTools uses the actual build systems and the offline GCC worker.
// Each phase starts without objects, using identical paths for debug data.
func TestBuildTools(t *testing.T) {
	gust := os.Getenv("GUST_TEST_BUILD_TOOLS")
	if gust == "" {
		t.Skip("run make buildtoolcheck with the installed tools")
	}
	for _, tc := range []struct {
		name     string
		generate [][]string
		build    []string
		outputs  []string
	}{
		{"Autotools", [][]string{{"autoreconf", "-fi"}, {"./configure", "CC=gcc", "CXX=g++"}},
			[]string{"make", "-j2"}, []string{"value.o", "main.o", "example"}},
		{"Meson", [][]string{{"meson", "setup", "build"}},
			[]string{"meson", "compile", "-C", "build", "-j2"}, []string{"build/example.p/value.c.o", "build/example.p/main.cpp.o", "build/example"}},
		{"SCons", nil, []string{"scons", "-j2"}, []string{"value.o", "main.o", "example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			c := workerCheck{root: root}
			project := filepath.Join(root, "a project")
			write := func(name, text string) {
				t.Helper()
				if err := c.write(name, text); err != nil {
					t.Fatal(err)
				}
			}
			write("configure.ac", "AC_INIT([fixture],[1])\nAM_INIT_AUTOMAKE([foreign])\nAC_PROG_CC\nAC_PROG_CXX\nAC_CONFIG_FILES([Makefile])\nAC_OUTPUT\n")
			write("Makefile.am", "bin_PROGRAMS = example\nexample_SOURCES = value.c main.cpp value.h\n")
			write("meson.build", "project('fixture', 'c', 'cpp')\nexecutable('example', 'value.c', 'main.cpp')\n")
			write("SConstruct", "Program('example', ['value.c', 'main.cpp'])\n")
			write("value.c", "#include \"value.h\"\nint value(void) { return VALUE; }\n")
			write("main.cpp", `#include <map>
extern "C" int value();
template<int N> struct Key {
    int n;
    bool operator<(const Key &other) const { return n < other.n; }
};
template<int N> int sum(int v) {
    std::map<Key<N>, int> values = {{{N}, v}};
    return values.at({N}) + sum<N-1>(v);
}
template<> int sum<0>(int) { return 0; }
int main() { return sum<16>(value()); }
`)
			write("value.h", "#define VALUE 21\n")
			if err := os.WriteFile(filepath.Join(root, "sortie"), []byte(workerStandIn), 0700); err != nil {
				t.Fatal(err)
			}
			env := []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8",
				"CC=gcc", "CXX=g++", "CFLAGS=-O1 -Wall", "CXXFLAGS=-O2 -Wall", "SOURCE_DATE_EPOCH=1600000000",
				"GUST_WORKERS=gust-gcc-fixture", "GUST_SORTIE=" + filepath.Join(root, "sortie"), "GUST_ROUTE=remote",
				"GUST_WORKER_SLOTS=2", "GUST_LOCAL_JOBS=1", "GUST_CPP_SCAN_JOBS=2", "GUST_KEEPALIVE=off",
				"GUST_CONFIG=" + filepath.Join(root, "workers.json"), "GUST_CACHE_DIR=" + filepath.Join(root, "cache"),
				"FIXTURE_ROOT=" + root, "LAUNCHER_CANARY=not-for-actions"}
			run := func(phase string, args []string, fail bool) (string, int) {
				t.Helper()
				if phase != "plain" {
					args = slices.Concat([]string{gust, "--trace=json"}, args)
				}
				cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
				cmd.Env, cmd.Dir, cmd.WaitDelay = env, project, 5*time.Second
				start := time.Now()
				log, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || (err != nil) != fail || (fail && !bytes.Contains(log, []byte("fixture_failure"))) {
					t.Fatalf("%s %v: %v\n%s", phase, args, err, log)
				}
				s := cmd.ProcessState
				t.Logf("%-8s wall=%s cpu=%s peak_KiB=%d", phase, time.Since(start).Round(time.Millisecond),
					(s.UserTime() + s.SystemTime()).Round(time.Millisecond), s.SysUsage().(*syscall.Rusage).Maxrss)
				return string(log), s.ExitCode()
			}
			for _, args := range tc.generate {
				log, _ := run("setup", args, false)
				if !strings.Contains(log, `"event":"pass"`) {
					t.Fatalf("missing setup delegation: %s", log)
				}
			}
			build := func(phase string, routes ...string) map[string][]byte {
				t.Helper()
				for _, name := range tc.outputs {
					if err := os.Remove(filepath.Join(project, name)); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				log, _ := run(phase, tc.build, false)
				if (phase == "launcher" && !strings.Contains(log, "custom compiler command")) ||
					(phase == "builder" && !strings.Contains(log, "custom object builder")) ||
					(phase == "custom" && !strings.Contains(log, "project compiler search path")) {
					t.Fatalf("missing SCons delegation reason: %s", log)
				}
				var seen []string
				for line := range strings.SplitSeq(log, "\n") {
					var ev struct{ Event, Name, Command, Worker, Reason string }
					if json.Unmarshal([]byte(line), &ev) != nil || ev.Command != "gcc" || ev.Name == "" {
						continue
					}
					if ev.Event == "remote" && ev.Worker != "gust-gcc-fixture" {
						t.Fatalf("wrong worker: %s", log)
					}
					seen = append(seen, ev.Name+"="+ev.Event)
				}
				slices.Sort(seen)
				if !slices.Equal(routes, seen) {
					t.Fatalf("%s wanted %v, got %v\n%s", phase, routes, seen, log)
				}
				result := map[string][]byte{}
				for _, name := range tc.outputs {
					data, err := os.ReadFile(filepath.Join(project, name))
					if err != nil || len(data) == 0 {
						t.Fatalf("%s missing %s: %v", phase, name, err)
					}
					result[name] = data
				}
				return result
			}
			plain := build("plain")
			for _, phase := range []string{"cold", "replay", "edited", "outage"} {
				first, second := "hit", "hit"
				switch phase {
				case "cold":
					first, second = "remote", "remote"
				case "edited", "outage":
					value := "22"
					second = "remote"
					if phase == "outage" {
						value, second = "23", "local"
						if err := os.WriteFile(filepath.Join(root, "down"), nil, 0600); err != nil {
							t.Fatal(err)
						}
					}
					write("value.h", "#define VALUE "+value+"\n")
					next := build("plain")
					if bytes.Equal(next[tc.outputs[0]], plain[tc.outputs[0]]) {
						t.Fatal("header edit did not change plain object")
					}
					plain = next
				}
				if got := build(phase, "main.cpp="+first, "value.c="+second); !maps.EqualFunc(plain, got, bytes.Equal) {
					t.Fatalf("%s changed objects or program", phase)
				}
				if log, _ := run("no-op", tc.build, false); strings.Contains(log, `"command":"gcc"`) {
					t.Fatalf("unchanged build invoked GCC: %s", log)
				}
			}
			if tc.name == "Meson" {
				write("meson.build", `project('fixture', 'c', 'cpp')
executable('example', 'value.c', 'main.cpp')
custom_target('probe', input: 'value.c', output: 'saved.o',
  command: [find_program('gcc'), '-c', '@INPUT@', '-o', '@OUTPUT@'])
`)
				log, _ := run("regenerate", tc.build, false)
				run("plain", append(slices.Clone(tc.build), "probe"), false)
				if !strings.Contains(log, "regenerat") || !strings.Contains(log, `"event":"pass"`) {
					t.Fatalf("expected local Ninja regeneration: %s", log)
				}
			}
			if tc.name == "SCons" {
				write("launcher", "#!/bin/sh\nset -eu\ntest -z \"${GUST_INTERNAL_CPP_SOCKET-}\"\ncase $PATH in *gust-cc-*) exit 77;; esac\nexec \"$@\"\n")
				if err := os.Chmod(filepath.Join(project, "launcher"), 0700); err != nil {
					t.Fatal(err)
				}
				write("SConstruct", "env = Environment()\nfor key in ['CCCOM', 'CXXCOM']:\n    env[key] = './launcher ' + env[key]\nenv.Program('example', ['value.c', 'main.cpp'])\n")
				if got := build("launcher"); !maps.EqualFunc(plain, got, bytes.Equal) {
					t.Fatal("explicit launcher changed outputs")
				}
				write("SConstruct", `env = Environment()
env.Command('value.o', 'value.c', './launcher gcc -c $SOURCE -o $TARGET')
env.Command('main.o', 'main.cpp', './launcher g++ -c $SOURCE -o $TARGET')
env.Program('example', ['value.o', 'main.o'], LINK='g++')
`)
				if got := build("builder"); !maps.EqualFunc(plain, got, bytes.Equal) {
					t.Fatal("custom command changed outputs")
				}
				// Use the same bare name on a project-private search path.
				// A host alias here would silently bypass the chosen compiler.
				driver := filepath.Join(project, "tools", "gcc")
				write("tools/gcc", "#!/bin/sh\nset -eu\ntest -z \"${LAUNCHER_CANARY-}${GUST_INTERNAL_CPP_SOCKET-}\"\n: > selected\nexec /usr/bin/gcc \"$@\"\n")
				if err := os.Chmod(driver, 0700); err != nil {
					t.Fatal(err)
				}
				write("SConstruct", "env = Environment(CC='gcc', CXX='/usr/bin/g++')\nenv.PrependENVPath('PATH', Dir('tools').abspath)\nenv.Program('example', ['value.c', 'main.cpp'])\n")
				if got := build("custom"); !maps.EqualFunc(plain, got, bytes.Equal) {
					t.Fatal("custom compiler changed outputs")
				}
				if _, err := os.Stat(filepath.Join(project, "selected")); err != nil {
					t.Fatalf("SCons bypassed its private compiler: %v", err)
				}
			}
			write("value.c", "#error fixture_failure\n")
			if err := os.Remove(filepath.Join(project, tc.outputs[0])); err != nil {
				t.Fatal(err)
			}
			_, code := run("plain", tc.build, true)
			if _, got := run("failure", tc.build, true); code != got {
				t.Fatalf("failure exit %d, wanted %d", got, code)
			}
		})
	}
}
