package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gust/internal/fleet"
)

func configuration(live bool, names string) (fleet.Config, error) {
	c := fleet.Config{Workers: []string{"gust-1", "gust-2", "gust-3", "gust-4"}, Sortie: "sortie"}
	if live {
		var err error
		c, err = fleet.Load("", "")
		if err != nil {
			return c, err
		}
		if len(c.Workers) == 0 {
			return c, errors.New("no enrolled workers. Check gust workers list before a live run")
		}
	}
	if names != "" {
		selected := strings.Split(names, ",")
		if live {
			for _, name := range selected {
				if !slices.Contains(c.Workers, name) {
					return c, fmt.Errorf("%q is not enrolled", name)
				}
			}
		}
		c.Workers = selected
	}
	if len(c.Workers) > 4 {
		return c, errors.New("select up to four enrolled workers with --workers")
	}
	return c, c.Validate()
}

// Run the same bootstrap and binary protocol as a real Sortie SSH session.
// The fake CLI cannot list, start, stop or attach to any session.
const fakeSortie = `#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$3" = -- || exit 64
case "$2" in gust-*) ;; *) exit 64 ;; esac
printf '%s\n' "$2" >> "$FLEET_ROOT/contacts"
if test -f "$FLEET_ROOT/next-north.txt"; then
    mv "$FLEET_ROOT/next-north.txt" "$FLEET_ROOT/project/src/north.txt"
fi
home="$FLEET_ROOT/homes/$2"
mkdir -p "$home"
cd "$home"
exec env -i HOME="$home" PATH="$PATH" LC_ALL=C sh -c "$4"
`

// A provider with another command and other names, ending in the same session.
const otherTool = `#!/bin/sh
set -eu
test "$1 $3 $#" = 'run now 4' || exit 64
exec sortie exec "gust-${2#user@}" -- "$4"
`

const outage = `#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$3" = -- || exit 64
printf '%s\n' "$2" >> "$FLEET_ROOT/outage"
echo 'simulated Sortie outage' >&2
exit 75
`

const denyNetwork = `#!/bin/sh
echo 'offline check refuses downloads and SSH' >&2
exit 77
`

func (s *suite) setup() error {
	for _, d := range []string{"bin", "home", "project"} {
		if err := os.Mkdir(filepath.Join(s.root, d), 0700); err != nil {
			return err
		}
	}
	// Copy only the fixture's authored inputs. Never copy the checkout,
	// pre-existing Zig outputs or a caller's build cache into the test.
	data, err := os.ReadFile("examples/zig/build.zig")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.project, "build.zig"), data, 0600); err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(s.project, "src"), os.DirFS("examples/zig/src")); err != nil {
		return err
	}
	bin := filepath.Join(s.root, "bin")
	for name, script := range map[string]string{
		"sortie": fakeSortie, "other-tool": otherTool, "sortie-down": outage, "curl": denyNetwork, "wget": denyNetwork, "ssh": denyNetwork,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			return err
		}
	}
	// A GUST_ZIG override may be an alias such as zig16. Workers look for zig.
	if err := os.Symlink(s.zig, filepath.Join(bin, "zig")); err != nil {
		return err
	}
	return nil
}

// Compose child environments from scratch. A developer's saved sessions,
// GUST_VIA and GUST_WORKERS never influence an offline run, even on a machine
// configured to distribute every normal build.
func (s *suite) environment(cache string, fail bool) ([]string, error) {
	c := s.cfg
	if fail {
		c = fleet.Config{Workers: []string{"gust-outage"}, Sortie: "sortie-down"}
	}
	if c.Via == "" && strings.Contains(c.Sortie, "/") && !filepath.IsAbs(c.Sortie) {
		var err error
		c.Sortie, err = filepath.Abs(c.Sortie)
		if err != nil {
			return nil, err
		}
	}
	path := filepath.Join(s.root, "workers.json")
	cfg, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, cfg, 0600); err != nil {
		return nil, err
	}
	// Keep the launcher's ordinary Zig cache for the Maker executable and
	// compiler runtime. The fixture's local Zig and Gust stores start empty.
	global := filepath.Join(s.root, "zig-global")
	if base, err := os.UserCacheDir(); err == nil {
		global = filepath.Join(base, "zig")
	}
	if dir := os.Getenv("ZIG_GLOBAL_CACHE_DIR"); filepath.IsAbs(dir) {
		global = dir
	}
	env := []string{"LC_ALL=C", "NO_COLOR=1", "GUST_ZIG=" + s.zig, "GUST_CONFIG=" + path,
		"GUST_CACHE_DIR=" + filepath.Join(s.root, cache), "ZIG_GLOBAL_CACHE_DIR=" + global}
	runtime := s.runtime
	keep := "GUST_KEEPALIVE=1m"
	if runtime == "" {
		runtime, keep = s.root, "GUST_KEEPALIVE=off"
	}
	// Each check below proves work on the workers, so never compile here first.
	env = append(env, keep, "GUST_ROUTE=remote", "XDG_RUNTIME_DIR="+runtime)
	if shim := os.Getenv("GUST_ZIG_SHIM"); filepath.IsAbs(shim) {
		env = append(env, "GUST_ZIG_SHIM="+shim)
	}
	if s.live && !fail {
		// Keep the operator's SSH and Sortie login on the launcher. Preserve
		// the selected worker binary, but do not let it reach the fake outage.
		for _, v := range os.Environ() {
			key, _, _ := strings.Cut(v, "=")
			if strings.HasPrefix(key, "GUST_") || strings.HasPrefix(key, "ZIG_") || strings.HasPrefix(key, "NIX_") || key == "XDG_RUNTIME_DIR" ||
				slices.Contains([]string{"C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "LC_ALL", "NO_COLOR", "PWD"}, key) {
				continue
			}
			env = append(env, v)
		}
		if worker := os.Getenv("GUST_WORKER_BIN"); worker != "" {
			abs, err := filepath.Abs(worker)
			if err != nil {
				return nil, err
			}
			env = append(env, "GUST_WORKER_BIN="+abs)
		}
	} else {
		env = append(env, "FLEET_ROOT="+s.root, "HOME="+filepath.Join(s.root, "home"),
			"PATH="+strings.Join([]string{filepath.Join(s.root, "bin"), filepath.Dir(s.zig), "/usr/bin", "/bin"}, ":"))
	}
	return env, nil
}

func (s *suite) command(ctx context.Context, env []string, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = s.project
	cmd.Env = env
	// Give Gust a chance to close its worker pipes and reap its children.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}
