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
	"gust/internal/cppcompile"
)

// PATH shims intercept bare gcc/clang calls without editing Make variables,
// flags, MAKEFLAGS, or jobservers; already-wrapped commands route directly to real tools.
func (c compiler) shims(cmd *exec.Cmd, opts Options) (string, error) {
	return c.aliases(cmd, opts, false)
}

// TaskShims works when a build tool keeps PATH but filters route variables.
// Bind the private socket only when launching a compiler.
func TaskShims(cmd *exec.Cmd, launcher, socket string) (string, error) {
	c := compiler{program: launcher}
	return c.aliases(cmd, Options{CPPLauncher: launcher, CPPSocket: socket}, true)
}

func (c compiler) aliases(cmd *exec.Cmd, opts Options, filtered bool) (string, error) {
	drivers := compilers
	if opts.CPPLauncher != "" {
		drivers = slices.Concat(drivers, cppcompile.CrossDrivers())
	}
	if opts.CPPLauncher != "" || opts.FilCLauncher != "" {
		drivers = append(slices.Clone(drivers), "filcc", "fil++")
	}
	var names []string
	if c.program != "" || opts.FilCLauncher != "" {
		for _, name := range drivers {
			if exe := optional(name); exe != "" && !c.wrapped(exe) && (c.program != "" || cppcompile.IsFilC(exe)) {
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
	payload := ""
	if !filtered {
		payload = opts.payload()
	}
	var aliases []string
	// Pass original compiler PATH to CMake so persisted absolute paths outlive this build.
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
		} else if opts.FilCLauncher != "" && cppcompile.IsFilC(target) {
			fmt.Fprintf(&script, "exec %s %s \"$@\"\n", quote(opts.FilCLauncher), quote(target))
		} else if slices.Contains(drivers, name) {
			if filtered {
				fmt.Fprintf(&script, "export GUST_INTERNAL_CPP_SOCKET=%s\n", quote(opts.CPPSocket))
			}
			if opts.Trace {
				fmt.Fprintf(&script, "printf 'gust: %-8s %s\\n' >&2\n", name, c.label)
			}
			for _, kv := range c.settings {
				key, value, _ := strings.Cut(kv, "=")
				fmt.Fprintf(&script, "export %s=%s\n", key, quote(value))
			}
			if filepath.Base(c.program) == linkShim {
				fmt.Fprintf(&script, "set -- %s \"$@\"\n", quote(target))
				script.WriteString(compileFastPath)
				fmt.Fprintf(&script, "exec %s \"$@\"\n", quote(c.program))
			} else {
				fmt.Fprintf(&script, "exec %s %s \"$@\"\n", quote(c.program), quote(target))
			}
		} else {
			fmt.Fprintf(&script, "exec %s \"$@\"\n", quote(target))
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script.String()), 0700); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	if filtered {
		return dir, nil
	}
	// Generated Ninja/Make graphs may invoke CMake's persistent launcher directly.
	c.route(cmd, "C", opts)
	cmd.Env = append(cmd.Env, routePrefix+"DIR="+dir)
	cmd.Env = append(cmd.Env, aliases...)
	// Absolute /path/to/ccache bypasses our alias; ensure its bare "cc" lookup finds the real compiler.
	if _, explicit := os.LookupEnv("CCACHE_PATH"); !explicit && optional("ccache") != "" {
		cmd.Env = append(cmd.Env, "CCACHE_PATH="+cleanPath())
	}
	return dir, nil
}

// packageEnv configures CMake inside package builds without overriding explicit project settings.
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
	for _, key := range launcherKeys() {
		if _, explicit := os.LookupEnv(key); !explicit {
			cmd.Env = append(cmd.Env, key+"="+launcher)
		}
	}
}

// PrepareCompilerShims wires temporary compiler aliases onto cmd; caller removes returned dir if non-empty.
func PrepareCompilerShims(cmd *exec.Cmd, opts Options) (string, error) {
	cmd.Env = buildEnv()
	if opts.NoCache {
		return "", nil
	}
	c := selectCompiler(opts, opts.sortieDistcc(cmd))
	if c.program == "" {
		return "", nil
	}
	dir, err := c.shims(cmd, opts)
	if err != nil || dir == "" {
		return "", err
	}
	cmd.Env = append(cmd.Env, "PATH="+dir+":"+cleanPath())
	return dir, nil
}

// LookupTool resolves name outside any enclosing Gust temporary shim directory.
func LookupTool(name string) (string, error) { return lookup(name) }

// HasTool reports whether name resolves to an absolute executable on PATH.
func HasTool(name string) bool { return optional(name) != "" }

// CleanPath returns PATH without any enclosing Gust temporary shim directory.
func CleanPath() string { return cleanPath() }

// WritePathWrapper installs a POSIX wrapper in dir that removes dir from PATH
// before executing body.
func WritePathWrapper(dir, name, body string) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(shimHeader+body), 0700)
}

// ShellQuote quotes value for safe single-quoted POSIX shell interpolation.
func ShellQuote(value string) string { return quote(value) }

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
