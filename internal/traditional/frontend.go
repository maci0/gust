package traditional

import (
	"context"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BuildFrontend accepts an explicit configure path, never a PATH lookup for
// an executable from the current checkout.
func BuildFrontend(tool string) bool {
	return strings.HasSuffix(tool, "/configure") || slices.Contains([]string{"autoreconf", "meson", "scons", "bitbake"}, tool)
}

// DelegateReason identifies commands that must see the original environment
// before opening a pool or installing aliases.
func DelegateReason(tool string, args []string) string {
	switch tool {
	case "meson":
		if len(args) == 0 || args[0] != "compile" {
			return "only meson compile wraps compiler commands"
		}
	case "scons":
		if !defaultSite(args, runtime.GOOS) {
			return "preserving SCons site selection"
		}
	case "bitbake":
		return "BitBake controls the task environment"
	default:
		return "Autotools configuration stays local before gust make"
	}
	return ""
}

// MesonReady asks Ninja whether it would regenerate the manifest. Meson
// can otherwise persist temporary find_program paths in the new build.
func MesonReady(ctx context.Context, args []string) bool {
	dir := "."
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-C":
			i++
			if i >= len(args) {
				return false
			}
			dir = args[i]
		case strings.HasPrefix(arg, "-C"):
			dir = arg[2:]
		case arg == "-v" || arg == "--verbose", strings.HasPrefix(arg, "-j"), strings.HasPrefix(arg, "-l"),
			arg == "--jobs" || strings.HasPrefix(arg, "--jobs="), arg == "--load-average" || strings.HasPrefix(arg, "--load-average="):
			continue
		case strings.HasPrefix(arg, "-"), arg == "reconfigure":
			return false
		}
	}
	if os.Getenv("NINJA") != "" || dir == "" || optional("meson") == "" {
		return false
	}
	manifest, err := os.Stat(filepath.Join(dir, "build.ninja"))
	if err != nil || !manifest.Mode().IsRegular() {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, optional("ninja"), "-n", "build.ninja")
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, buildEnv(), time.Second
	out, err := cmd.Output()
	return err == nil && string(out) == "ninja: no work to do.\n"
}

// --site-dir replaces every normal SCons site. Only inject a site when
// all default locations are known to be absent.
func defaultSite(args []string, platform string) bool {
	home := os.Getenv("HOME")
	if os.Getenv("SCONSFLAGS") != "" || !filepath.IsAbs(home) {
		return false
	}
	dir := "."
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-C" || arg == "--directory":
			i++
			if i >= len(args) {
				return false
			}
			arg = args[i]
		case strings.HasPrefix(arg, "-C"):
			arg = arg[2:]
		case strings.HasPrefix(arg, "--directory="):
			arg = strings.TrimPrefix(arg, "--directory=")
		case strings.HasPrefix(arg, "-j"), strings.HasPrefix(arg, "--jobs="), arg == "--jobs",
			arg == "-s", arg == "--silent", arg == "-Q", arg == "-k", arg == "--keep-going":
			continue
		case strings.HasPrefix(arg, "-"):
			return false
		default:
			continue
		}
		if dir != "." || arg == "" {
			return false
		}
		dir = arg
	}
	roots := []string{dir, filepath.Join(home, ".scons"), "/usr/share/scons"}
	if platform == "darwin" {
		roots = append(roots, "/Library/Application Support/SCons", "/opt/local/share/scons",
			"/sw/share/scons", filepath.Join(home, "Library/Application Support/SCons"))
	}
	for _, root := range roots {
		if _, err := os.Stat(root + "/site_scons"); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

//go:embed scons_site.py
var sconsSite []byte

func (c compiler) scons(cmd *exec.Cmd, opts Options) string {
	// A clean action cannot inherit distcc hosts or an sccache server.
	if opts.CPPLauncher == "" && c.label != "ccache" {
		opts.trace("scons", "no eligible action wrapper")
		return ""
	}
	var routes exec.Cmd
	dir, err := c.shims(&routes, opts)
	if err == nil && dir != "" {
		if err = os.WriteFile(filepath.Join(dir, "site_init.py"), sconsSite, 0600); err == nil {
			for _, kv := range routes.Env {
				if strings.HasPrefix(kv, routePrefix) {
					cmd.Env = append(cmd.Env, kv)
				}
			}
			cmd.Env = append(cmd.Env, routePrefix+"SCONS_SOCKET="+opts.CPPSocket,
				routePrefix+"SCONS_JSON="+strconv.FormatBool(opts.TraceJSON))
			cmd.Args = slices.Insert(cmd.Args, 1, "--site-dir="+dir)
			opts.trace("scons", "compiler aliases available to object actions")
			return dir
		}
	}
	opts.trace("scons", "could not prepare compiler aliases")
	return dir
}
