package traditional

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/shim"
	"gust/internal/store"
)

// Route variables exist only in the launched build. The shim consumes them,
// restores PATH and replaces itself with the selected executable.
const routePrefix = "GUST_INTERNAL_TRAD_"

func toolKey(name string) string {
	s := strings.ReplaceAll(name, "++", "XX")
	s = strings.ReplaceAll(s, "-", "_")
	return routePrefix + "TOOL_" + strings.ToUpper(s)
}

// LookupClean resolves name on PATH while ignoring any enclosing Gust shim directory.
func LookupClean(name string) (string, error) {
	return lookup(name)
}

// CleanEnv strips Gust internal shim routing vars and restores original PATH.
func CleanEnv() []string {
	return buildEnv()
}

// Undo enclosing Make's shims only for lookups/child so outer Make keeps its own shims.
func lookup(name string) (string, error) {
	resolved, err := exec.LookPath(name)
	parent := os.Getenv(routePrefix + "DIR")
	if err != nil || parent == "" || filepath.Dir(resolved) != parent {
		return resolved, err
	}
	original := os.Getenv(toolKey(name))
	if !filepath.IsAbs(original) || filepath.Dir(original) == parent {
		return "", exec.ErrNotFound
	}
	return exec.LookPath(original)
}

func cleanPath() string {
	path, parent := os.Getenv("PATH"), os.Getenv(routePrefix+"DIR")
	if parent == "" {
		return path
	}
	parts := filepath.SplitList(path)
	parts = slices.DeleteFunc(parts, func(dir string) bool { return dir == parent })
	return strings.Join(parts, string(os.PathListSeparator))
}

func buildEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, routePrefix) || strings.HasPrefix(kv, "GUST_INTERNAL_COSMO_TRACE=") ||
			strings.HasPrefix(kv, linkWrapper+"=") || strings.HasPrefix(kv, linkTrace+"=")
	})
	if os.Getenv(routePrefix+"DIR") != "" {
		env = append(env, "PATH="+cleanPath())
	}
	return env
}

func (o Options) payload() string {
	if !shim.Available() {
		return ""
	}
	cache, err := store.UserDir()
	if err == nil {
		var path string
		path, err = shim.Install(cache)
		if err == nil {
			return path
		}
	}
	o.trace("shim", "cannot install embedded shim: "+err.Error())
	return ""
}

// Give persisted CMake launchers a stable cache path beside the shim, never a temp PATH dir.
func (o Options) launcher(alias string) string {
	payload := o.payload()
	if payload == "" {
		return ""
	}
	name := filepath.Join(filepath.Dir(payload), alias)
	target := filepath.Base(payload)
	if err := os.Symlink(target, name); err == nil {
		return name
	}
	if link, err := os.Readlink(name); err == nil && link == target {
		return name
	}
	o.trace(alias, "cannot install compiler launcher")
	return ""
}

func (c compiler) route(cmd *exec.Cmd, role string, opts Options) {
	if c.program != "" {
		cmd.Env = append(cmd.Env, routePrefix+role+"="+c.program)
		if opts.Trace {
			cmd.Env = append(cmd.Env, routePrefix+role+"_TRACE="+c.label)
		}
		for _, kv := range c.settings {
			cmd.Env = append(cmd.Env, routePrefix+"SET_"+kv)
		}
	}
	if role == "C" && opts.FilCLauncher != "" {
		cmd.Env = append(cmd.Env, routePrefix+"FILC="+opts.FilCLauncher)
	}
	if role == "C" && opts.CosmoWrapper != "" {
		cmd.Env = append(cmd.Env, routePrefix+"COSMO="+opts.CosmoWrapper)
		if opts.TraceJSON {
			cmd.Env = append(cmd.Env, "GUST_INTERNAL_COSMO_TRACE=json")
		} else if opts.Trace {
			cmd.Env = append(cmd.Env, "GUST_INTERNAL_COSMO_TRACE=1")
		}
	}
}

func (c compiler) direct(cmd *exec.Cmd, exe, tool string, args []string, opts Options) {
	alias, role := "gust-cc", "C"
	if tool == "rustc" {
		alias, role = "gust-rustc", "RUST"
	}
	if launcher := opts.launcher(alias); launcher != "" {
		c.route(cmd, role, opts)
		cmd.Path = launcher
	} else {
		opts.trace(tool, c.label)
		cmd.Env = append(cmd.Env, c.settings...)
		cmd.Path = c.program
	}
	cmd.Args = append([]string{cmd.Path, exe}, args...)
}

// Keep -c on the compiler's usual route, as in the embedded launcher.
const compileFastPath = `if [ "${GUST_INTERNAL_LINK_WRAPPER+x}" = x ]; then
    for arg do
        if [ "$arg" = -c ]; then
            wrapper=$GUST_INTERNAL_LINK_WRAPPER
            unset GUST_INTERNAL_LINK_WRAPPER GUST_INTERNAL_LINK_TRACE
            if [ -n "$wrapper" ]; then exec "$wrapper" "$@"; fi
            exec "$@"
        fi
    done
fi
`

// Non-Zig fallback CMake launcher stores no project args or user paths; runs original compiler outside Gust.
const cmakeFallback = `#!/bin/sh
set -eu
case "$1" in
    */filcc|*/fil++|*/build/bin/clang|*/build/bin/clang++)
        if [ -n "${GUST_INTERNAL_TRAD_FILC:-}" ]; then exec "$GUST_INTERNAL_TRAD_FILC" "$@"; fi
        ;;
esac
case "${1##*/}" in
    cosmocc|cosmoc++|unknown-unknown-cosmo-cc|unknown-unknown-cosmo-c++|x86_64-unknown-cosmo-cc|x86_64-unknown-cosmo-c++|aarch64-unknown-cosmo-cc|aarch64-unknown-cosmo-c++)
        if [ -n "${GUST_INTERNAL_TRAD_COSMO:-}" ]; then exec "$GUST_INTERNAL_TRAD_COSMO" "$@"; fi
        exec "$@"
        ;;
esac
if [ -z "${GUST_INTERNAL_TRAD_C:-}" ]; then exec "$@"; fi
case "${1##*/}" in ccache|sccache|distcc|gust) exec "$@" ;; esac
if [ -n "${GUST_INTERNAL_TRAD_C_TRACE:-}" ]; then
    printf 'gust: gust-cc  %s\n' "$GUST_INTERNAL_TRAD_C_TRACE" >&2
fi
if [ "${GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX+x}" = x ]; then
    if [ -z "$GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX" ] || [ -z "${CCACHE_PREFIX+x}" ]; then
        export CCACHE_PREFIX="$GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX"
    fi
fi
if [ "${GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX_CPP+x}" = x ]; then
    export CCACHE_PREFIX_CPP="$GUST_INTERNAL_TRAD_SET_CCACHE_PREFIX_CPP"
fi
if [ "${GUST_INTERNAL_TRAD_SET_CCACHE_REMOTE_STORAGE+x}" = x ]; then
    export CCACHE_REMOTE_STORAGE="$GUST_INTERNAL_TRAD_SET_CCACHE_REMOTE_STORAGE"
fi
if [ "${GUST_INTERNAL_TRAD_SET_SCCACHE_IGNORE_SERVER_IO_ERROR+x}" = x ]; then
    export SCCACHE_IGNORE_SERVER_IO_ERROR="$GUST_INTERNAL_TRAD_SET_SCCACHE_IGNORE_SERVER_IO_ERROR"
fi
` + compileFastPath + `exec "$GUST_INTERNAL_TRAD_C" "$@"
`

func fallbackLauncher() (string, error) {
	cache, err := store.UserDir()
	if err != nil {
		return "", err
	}
	data := []byte(cmakeFallback)
	path := filepath.Join(cache, "shims", store.Sum(data), "gust-cc")
	st, err := os.Lstat(path)
	if err == nil && st.Mode().IsRegular() && st.Mode().Perm() == 0700 && st.Size() == int64(len(data)) {
		if prev, err := os.ReadFile(path); err == nil && bytes.Equal(prev, data) {
			return path, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return path, store.Atomic(path, 0700, func(w io.Writer) error { _, err := w.Write(data); return err })
}

func (c compiler) cmake(cmd *exec.Cmd, args []string, opts Options) {
	launcher := opts.launcher("gust-cc")
	c.route(cmd, "C", opts)
	if launcher == "" {
		path, err := fallbackLauncher()
		if err != nil {
			opts.trace("cmake", "cannot prepare launcher: "+err.Error())
			return
		}
		launcher = path
	}
	configureCMake(cmd, args, launcher, opts)
}
