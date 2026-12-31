package traditional

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/cosmo"
)

// Make expands CC and CXX differently across projects. PATH shims also cover
// recipes spelling gcc or clang directly, without editing variables, flags,
// MAKEFLAGS, or the recursive jobserver. Already wrapped commands get a direct
// route to the real launcher so it finds the original compiler on PATH.
func (c compiler) shims(cmd *exec.Cmd, opts Options) (string, error) {
	var names []string
	if c.program != "" {
		for _, name := range compilers {
			if exe := optional(name); exe != "" && !c.wrapped(exe) {
				names = append(names, name)
			}
		}
	}
	if opts.CosmoWrapper != "" {
		for _, name := range cosmo.Drivers {
			if exe := optional(name); exe != "" && !c.wrapped(exe) {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	dir, err := os.MkdirTemp("", "gust-cc-")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, ":\r\n") {
		os.RemoveAll(dir)
		return "", errors.New("cannot place a compiler shim in this temporary directory")
	}
	payload := opts.payload()
	var aliases []string
	// Run an ordinary CMake configuration against the original compiler
	// paths. CMake persists absolute paths beyond this build's lifetime.
	for _, name := range slices.Concat(names, launchers, []string{"cmake"}) {
		target := optional(name)
		if target == "" {
			continue
		}
		aliases = append(aliases, toolKey(name)+"="+target)
		if payload != "" {
			if err := os.Symlink(payload, filepath.Join(dir, name)); err != nil {
				os.RemoveAll(dir)
				return "", err
			}
			continue
		}
		var script strings.Builder
		script.WriteString(shimHeader)
		if cosmo.IsDriver(name) {
			if opts.TraceJSON {
				script.WriteString("export GUST_INTERNAL_COSMO_TRACE=json\n")
			} else if opts.Trace {
				script.WriteString("export GUST_INTERNAL_COSMO_TRACE=1\n")
			}
			fmt.Fprintf(&script, "exec %s %s \"$@\"\n", quote(opts.CosmoWrapper), quote(target))
		} else if slices.Contains(compilers, name) {
			if opts.Trace {
				fmt.Fprintf(&script, "printf 'gust: %-8s %s\\n' >&2\n", name, c.label)
			}
			for _, kv := range c.settings {
				key, value, _ := strings.Cut(kv, "=")
				fmt.Fprintf(&script, "export %s=%s\n", key, quote(value))
			}
			fmt.Fprintf(&script, "exec %s %s \"$@\"\n", quote(c.program), quote(target))
		} else {
			fmt.Fprintf(&script, "exec %s \"$@\"\n", quote(target))
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script.String()), 0700); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	// A generated Ninja or Make graph may also call CMake's persistent
	// launcher directly, even in a source build with shell PATH shims.
	c.route(cmd, "C", opts)
	cmd.Env = append(cmd.Env, routePrefix+"DIR="+dir)
	cmd.Env = append(cmd.Env, aliases...)
	// An absolute /path/to/ccache in a recipe bypasses our ccache alias.
	// Its own lookup of a bare "cc" must still find the actual compiler.
	if _, explicit := os.LookupEnv("CCACHE_PATH"); !explicit && optional("ccache") != "" {
		cmd.Env = append(cmd.Env, "CCACHE_PATH="+cleanPath())
	}
	return dir, nil
}

// packageEnv covers the CMake projects that a package build configures. Their
// own command lines and environment settings still take precedence.
func (c compiler) packageEnv(cmd *exec.Cmd, opts Options) {
	launcher := opts.launcher("gust-cc")
	if launcher == "" {
		var err error
		if launcher, err = fallbackLauncher(); err != nil {
			opts.trace("makepkg", "cannot prepare launcher: "+err.Error())
			return
		}
	}
	cmd.Env = append(cmd.Env, routePrefix+"CMAKE=1")
	for _, key := range []string{cmakeC, cmakeCXX} {
		if _, explicit := os.LookupEnv(key); !explicit {
			cmd.Env = append(cmd.Env, key+"="+launcher)
		}
	}
}

const shimHeader = `#!/bin/sh
dir=${0%/*}
case ":$PATH:" in
    *:"$dir":*)
        path=:$PATH:
        path=${path%%:"$dir":*}:${path#*:"$dir":}
        path=${path#:}
        PATH=${path%:}
        export PATH
        ;;
esac
`

func isShim(path string) bool {
	return strings.HasPrefix(filepath.Base(filepath.Dir(path)), "gust-cc-")
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
