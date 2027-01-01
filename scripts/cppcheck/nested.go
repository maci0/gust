package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const nestedMakefile = `CC = cc
objects = one.o two.o three.o four.o
all: $(objects) sub
sub:
	+$(MAKE) -C sub
.PHONY: all sub
`

const nestedCMake = `cmake_minimum_required(VERSION 3.20)
project(nested C)
add_library(nested OBJECT one.c two.c three.c four.c sub/five.c)
`

// nestedCase runs one build in which Gust starts Gust again.
type nestedCase struct {
	name string
	// steps are shell commands. "gust" is on PATH.
	steps []string
	env   []string
	// cc is a compiler that comes first on PATH: "script", "link" or none.
	cc string
	// local says that no compile may reach a worker.
	local bool
	// either says that the outer build may use the client or a worker.
	either bool
	// fails is the message of a build that must end with an error.
	fails string
}

var nestedCases = []nestedCase{
	{name: "compiler variable", steps: []string{"gust make -j4 CC='gust cc'"}},
	{name: "compiler and Make variables", steps: []string{"gust make -j4 CC='gust gcc' MAKE='gust make'"}},
	{name: "Make from a shell in Make", steps: []string{`gust make -j4 MAKE="sh -c 'exec gust make \"\$\$@\"' sh"`}},
	{name: "compiler variable with ccache", steps: []string{"gust make -j4 CC='gust cc'"}, env: []string{"CCACHE_DISABLE="}},
	{name: "ccache before Gust", steps: []string{"gust make -j4 CC='ccache gust cc'"}, env: []string{"CCACHE_DISABLE="}},
	{name: "automatic route", steps: []string{"gust make -j4 CC='gust cc'"}, env: []string{"GUST_ROUTE=auto", "GUST_LOCAL_JOBS=1"}, either: true},
	{name: "Make default jobs with workers", steps: []string{"gust make"}, env: []string{"GUST_ROUTE=auto", "GUST_LOCAL_JOBS=1", "GUST_WORKER_SLOTS=3"}, either: true},
	{name: "CMake with a compiler variable", steps: []string{
		"CC='gust cc' gust cmake -G Ninja -S . -B .", "gust cmake --build . -j4"}},
	{name: "CMake with one local slot", steps: []string{
		"CC='gust cc' gust cmake -G Ninja -S . -B .", "touch \"$FIXTURE_ROOT/down\"", "gust cmake --build . -j4"},
		env: []string{"GUST_LOCAL_JOBS=1"}, local: true},
	{name: "compiler script on PATH", steps: []string{"gust make -j4"}, cc: "script"},
	{name: "compiler link on PATH", steps: []string{"gust make -j4"}, cc: "link"},
	{name: "compiler script and variable", steps: []string{"gust make -j4 CC='gust cc'"}, cc: "script"},
	{name: "CMake with a compiler script", steps: []string{
		"gust cmake -G Ninja -S . -B .", "gust ninja -j4"}, cc: "script"},
	{name: "shell", steps: []string{"gust bash -c 'make -j4'"}},
	{name: "Gust in a shell", steps: []string{"gust bash -c 'gust make -j4'"}},
	{name: "compiler variable in a shell", steps: []string{`gust bash -c "gust make -j4 CC='gust cc'"`}},
	{name: "shell in a shell", steps: []string{`gust sh -c "gust bash -c 'make -j4'"`}},
	{name: "shell in a recipe", steps: []string{`gust make -j4 CC='gust sh -c "exec cc \"\$$@\"" sh'`}},
	{name: "shell with a compiler script", steps: []string{"gust bash -c 'make -j4'"}, cc: "script"},
	{name: "CMake in a shell", steps: []string{"gust bash -c 'cmake -G Ninja -S . -B . && gust ninja -j4'"}},
	{name: "local in a shell", steps: []string{"gust bash -c 'gust --local make -j4'"}, local: true},
	{name: "local shell", steps: []string{"gust --local bash -c 'make -j4'"}, local: true},
	{name: "local inside", steps: []string{"gust make -j4 CC='gust --local cc'"}, local: true},
	{name: "local inside with ccache", steps: []string{"gust make -j4 CC='gust --local cc'"}, local: true, env: []string{"CCACHE_DISABLE="}},
	{name: "no cache inside", steps: []string{"gust make -j4 CC='gust --no-cache cc'"}, local: true},
	{name: "no cache outside", steps: []string{"gust --no-cache make -j4 CC='gust --no-cache cc'"}, local: true},
	{name: "endless loop", steps: []string{"gust cc -c one.c -o one.o"}, cc: "loop", fails: "runs itself"},
}

func checkNestedCase(ctx context.Context, gust string, tc nestedCase) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	root, err := os.MkdirTemp("", "gust-nested-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return err
	}
	project, bin := filepath.Join(root, "project"), filepath.Join(root, "bin")
	files := map[string]string{
		"sortie":                 strings.Replace(workerStandIn, "set -eu\n", "set -eu\necho x >> \"$FIXTURE_ROOT/sessions\"\n", 1),
		"project/Makefile":       nestedMakefile,
		"project/sub/Makefile":   "CC = cc\nall: five.o\n",
		"project/CMakeLists.txt": nestedCMake,
	}
	sources := map[string]string{"one": "", "two": "", "three": "", "four": "", "five": "sub/"}
	for name, dir := range sources {
		files["project/"+dir+name+".c"] = "int " + name + "(int x) { return x * " + fmt.Sprint(len(name)) + "; }\n"
	}
	switch tc.cc {
	case "script":
		files["bin/cc"] = "#!/bin/sh\nexec gust cc \"$@\"\n"
	case "loop":
		// Nothing in this script says that it leads back to Gust.
		files["bin/cc"] = "#!/bin/sh\nexec \"$HELPER\" cc \"$@\"\n"
	}
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0700); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(bin, 0700); err != nil {
		return err
	}
	if err := os.Symlink(gust, filepath.Join(bin, "gust")); err != nil {
		return err
	}
	if tc.cc == "link" {
		if err := os.Symlink(gust, filepath.Join(bin, "cc")); err != nil {
			return err
		}
	}
	time.Sleep(50 * time.Millisecond) // See checkGenerator.

	env := append([]string{"HOME=" + root, "PATH=" + bin + ":/usr/bin:/bin", "LC_ALL=C.UTF-8", "CCACHE_DISABLE=1", "CCACHE_DIR=" + root + "/ccache",
		"GUST_WORKERS=gust-gcc-fixture", "GUST_SORTIE=" + root + "/sortie", "GUST_ROUTE=remote", "GUST_KEEPALIVE=off", "GUST_TRACE=json",
		"GUST_CONFIG=" + root + "/workers.json", "GUST_CACHE_DIR=" + root + "/cache", "FIXTURE_ROOT=" + root, "HELPER=" + bin + "/gust"}, tc.env...)
	if ccache := len(tc.env) != 0 && tc.env[0] == "CCACHE_DISABLE="; ccache {
		path, err := exec.LookPath("ccache")
		if errors.Is(err, exec.ErrNotFound) {
			return errNoCCache
		}
		if err != nil {
			return fmt.Errorf("ccache: %w", err)
		}
		if err := os.Symlink(path, filepath.Join(bin, "ccache")); err != nil {
			return err
		}
		// Only its absence turns ccache on.
		kept := env[:0]
		for _, kv := range env {
			if !strings.HasPrefix(kv, "CCACHE_DISABLE=") {
				kept = append(kept, kv)
			}
		}
		env = kept
	}
	var log bytes.Buffer
	for _, step := range tc.steps {
		cmd := exec.CommandContext(ctx, "sh", "-c", step)
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = project, env, &log, &log, 5*time.Second
		err := cmd.Run()
		if tc.fails != "" {
			if err == nil || ctx.Err() != nil || !strings.Contains(log.String(), tc.fails) {
				return fmt.Errorf("want an error with %q, got %v\n%s", tc.fails, err, tail(log.String()))
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w\n%s", step, err, tail(log.String()))
		}
	}

	seen, want := make(map[string]string), make(map[string]string)
	for line := range strings.SplitSeq(log.String(), "\n") {
		var e compilerEvent
		if json.Unmarshal([]byte(line), &e) != nil || e.Command != "gcc" {
			continue
		}
		name := strings.TrimSuffix(e.Name, ".c")
		if _, ok := sources[name]; !ok {
			continue
		}
		if seen[name] != "" {
			return fmt.Errorf("%s was compiled twice\n%s", name, tail(log.String()))
		}
		if tc.either && e.Event == "local" {
			e.Event = "remote"
		}
		seen[name] = e.Event
	}
	for name, dir := range sources {
		if !tc.local {
			want[name] = "remote"
		}
		object := filepath.Join(project, dir+name+".o")
		source := dir + name + ".c"
		if _, err := os.Stat(filepath.Join(project, "build.ninja")); err == nil {
			object = filepath.Join(project, "CMakeFiles/nested.dir", source+".o")
			source = filepath.Join(project, source)
		}
		got, err := os.ReadFile(object)
		if err != nil {
			return fmt.Errorf("%w\n%s", err, tail(log.String()))
		}
		plain := exec.CommandContext(ctx, "/usr/bin/cc", "-c", source, "-o", filepath.Join(root, "plain.o"))
		plain.Dir = project
		if out, err := plain.CombinedOutput(); err != nil {
			return fmt.Errorf("plain compile: %w\n%s", err, out)
		}
		if expected, err := os.ReadFile(filepath.Join(root, "plain.o")); err != nil || !bytes.Equal(got, expected) {
			return fmt.Errorf("%s differs from a plain build (%v)", object, err)
		}
	}
	if tc.local {
		for name, event := range seen {
			if event == "remote" {
				return fmt.Errorf("%s reached a worker\n%s", name, tail(log.String()))
			}
		}
		return nil
	}
	if !maps.Equal(seen, want) {
		return fmt.Errorf("actions %v, want %v\n%s", seen, want, tail(log.String()))
	}
	// Every inner Gust shares the outer build's connections. A build opens at
	// most four to one worker, and five compiles alone would open five.
	sessions, err := os.ReadFile(filepath.Join(root, "sessions"))
	if limit := 4 * len(tc.steps); err != nil || bytes.Count(sessions, []byte("x")) > limit {
		return fmt.Errorf("%d worker sessions, want at most %d (%v)", bytes.Count(sessions, []byte("x")), limit, err)
	}
	return nil
}

func tail(s string) string { return s[max(0, len(s)-1500):] }
