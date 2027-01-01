//go:build linux && amd64

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTurboAddon(t *testing.T) {
	turbo := os.Getenv("GUST_TEST_TURBO")
	if turbo == "" {
		t.Skip("run make turbocheck with Node, npm, GCC and Bubblewrap")
	}
	c := workerCheck{root: t.TempDir()}
	project := filepath.Join(c.root, "a project")
	write := func(name, text string) {
		t.Helper()
		if err := c.write(name, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(c.root, "sortie"), []byte(workerStandIn), 0700); err != nil {
		t.Fatal(err)
	}
	write("package.json", `{"name":"workspace","private":true,"packageManager":"npm@12.2.3","workspaces":["packages/*"]}`)
	write("package-lock.json", `{"name":"workspace","lockfileVersion":3,"packages":{"":{"name":"workspace","workspaces":["packages/*"]},"node_modules/native":{"resolved":"packages/native","link":true},"packages/native":{}}}`)
	write("turbo.json", `{"tasks":{"build":{"outputs":["out/**"]}}}`)
	write(".gitignore", ".turbo/\npackages/native/out/\n")
	write("packages/native/package.json", `{"name":"native","private":true,"scripts":{"build":"sh build.sh"}}`)
	write("packages/native/build.sh", `set -e
test -z "$GUST_INTERNAL_CPP_SOCKET$GUST_WORKERS$LAUNCHER_CANARY"
mkdir -p out
gcc -O2 -I/usr/include/node -fPIC -MMD -MF out/addon.d -c addon.c -o out/addon.o
g++ -O2 -fPIC -MMD -MF out/value.d -c value.cpp -o out/value.o
g++ -shared out/addon.o out/value.o -o out/example.node
`)
	write("packages/native/addon.c", `#include <node_api.h>
extern int value(void);
NAPI_MODULE_INIT() {
    napi_value result;
    napi_create_int32(env, value(), &result);
    return result;
}
`)
	write("packages/native/value.cpp", `#include "value.h"
#include <map>
template<int N> struct Key {
    int value;
    bool operator<(const Key &b) const { return value < b.value; }
};
template<int N> int add() {
    std::map<Key<N>, int> m{{{1}, 1}};
    return m.at({1}) + add<N - 1>();
}
template<> int add<0>() { return VALUE; }
extern "C" int value() { return add<16>(); }
`)
	write("packages/native/value.h", "#define VALUE 26\n")

	run := func(cache string, args ...string) (string, int) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "bwrap", append([]string{
			"--unshare-all", "--die-with-parent", "--ro-bind", "/usr", "/usr",
			"--ro-bind", "/bin", "/bin", "--ro-bind", "/lib", "/lib", "--ro-bind", "/lib64", "/lib64",
			"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--bind", c.root, "/work",
			"--ro-bind", turbo, "/tools/turbo", "--ro-bind", os.Getenv("GUST_TEST_TURBO_GUST"), "/tools/gust",
			"--chdir", "/work/a project", "--"}, args...)...)
		cmd.Env = []string{"PATH=/tools:/usr/bin:/bin", "HOME=/work/home", "LC_ALL=C", "CI=1",
			"TURBO_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", "NO_UPDATE_NOTIFIER=1", "npm_config_offline=true",
			"npm_config_update_notifier=false", "GUST_WORKERS=gust-gcc-fixture", "GUST_ROUTE=remote",
			"GUST_SORTIE=/work/sortie", "GUST_KEEPALIVE=off", "GUST_CACHE_DIR=/work/" + cache,
			"GUST_LOCAL_JOBS=1", "GUST_WORKER_SLOTS=1", "FIXTURE_ROOT=/work", "LAUNCHER_CANARY=secret"}
		cmd.WaitDelay = 3 * time.Second
		log, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || t.Context().Err() != nil {
			t.Fatalf("%v: %v\n%s", args, err, log)
		}
		return string(log), cmd.ProcessState.ExitCode()
	}
	out := filepath.Join(project, "packages/native/out")
	build := func(cache, phase string, value int, want ...string) map[string][]byte {
		t.Helper()
		if err := os.RemoveAll(out); err != nil {
			t.Fatal(err)
		}
		cmd := []string{"/usr/bin/time", "-f", "usage wall=%e user=%U sys=%S peak_KiB=%M"}
		if cache != "plain" {
			cmd = append(cmd, "gust", "--trace=json")
			if cache == "local" {
				cmd = append(cmd, "--local")
			}
		}
		mode := "local:w"
		if phase == "task" {
			mode = "local:rw"
		}
		log, code := run(cache, append(cmd, "turbo", "run", "build", "--cache="+mode, "--concurrency=1")...)
		if code != 0 || (phase == "task") != strings.Contains(log, "cache hit, replaying logs") {
			t.Fatalf("%s %s exit %d:\n%s", cache, phase, code, log)
		}
		var got []string
		for line := range strings.SplitSeq(log, "\n") {
			if strings.HasPrefix(line, "usage ") {
				t.Logf("%-8s %-8s %s", cache, phase, line)
			}
			if !strings.HasPrefix(line, "{") {
				continue
			}
			var e struct {
				Event, Name, Command, Worker, Reason string
				Cached                               bool
			}
			if json.Unmarshal([]byte(line), &e) != nil || e.Command != "gcc" ||
				e.Event == "remote" && (e.Worker != "gust-gcc-fixture" || e.Cached) ||
				e.Event != "remote" && e.Worker != "" && phase != "outage" ||
				e.Event == "hit" && !e.Cached {
				t.Fatalf("unexpected compiler event: %s", line)
			}
			if phase == "outage" && e.Event == "unavailable" {
				continue
			}
			if e.Name == "" && e.Event == "local" && strings.Contains(e.Reason, "link") {
				e.Name = "link"
			}
			got = append(got, e.Name+"="+e.Event)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s %s: want %q, got %q\n%s", cache, phase, want, got, log)
		}
		files := map[string][]byte{}
		for _, name := range []string{"addon.o", "value.o", "addon.d", "value.d", "example.node"} {
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil || len(data) == 0 {
				t.Fatalf("missing %s: %v", name, err)
			}
			files[name] = data
		}
		if log, status := run(cache, "node", "-p", `require("./packages/native/out/example.node")`); status != 0 || strings.TrimSpace(log) != fmt.Sprint(value) {
			t.Fatalf("loaded addon returned %s (exit %d), want %d", log, status, value)
		}
		return files
	}
	ref := build("plain", "cold", 42)
	compare := func(cache, phase string, value int, routes ...string) {
		t.Helper()
		if !maps.EqualFunc(ref, build(cache, phase, value, routes...), bytes.Equal) {
			t.Fatalf("%s %s differs from plain Turborepo", cache, phase)
		}
	}
	for _, route := range []string{"local", "remote"} {
		compare(route, "cold", 42, "addon.c="+route, "link=local", "value.cpp="+route)
		compare(route, "task", 42)
		compare(route, "replay", 42, "addon.c=hit", "link=local", "value.cpp=hit")
	}
	write("packages/native/value.h", "#define VALUE 27\n")
	ref = build("plain", "edit", 43)
	compare("remote", "edit", 43, "addon.c=hit", "link=local", "value.cpp=remote")
	compare("remote", "replay", 43, "addon.c=hit", "link=local", "value.cpp=hit")
	if err := os.WriteFile(filepath.Join(c.root, "down"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	compare("outage", "outage", 43, "addon.c=local", "link=local", "value.cpp=local")
	write("packages/native/value.h", "#error broken_addon\n")
	args := []string{"turbo", "run", "build", "--cache=local:w", "--concurrency=1"}
	plain, status := run("plain", args...)
	wrapped, got := run("local", append([]string{"gust", "--local", "--trace=json"}, args...)...)
	if status == 0 || status != got || !strings.Contains(plain, "broken_addon") || !strings.Contains(wrapped, "broken_addon") {
		t.Fatalf("compiler failure differed: %d vs %d\n%s\n%s", status, got, plain, wrapped)
	}
}
