package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/store"
	"gust/internal/traditional"
)

const (
	reproDirEnv = "GUST_INTERNAL_REPRO_DIR"
	reproZigEnv = "GUST_INTERNAL_REPRO_ZIG"
)

// reprotestEligible reports whether Gust should wrap compilers invoked by
// reprotest. Remote/virtualized backends (chroot, qemu, lxc, ssh, ...) cannot
// see host-side temporary shim paths and always run unmodified.
func reprotestEligible(args []string) (bool, string) {
	afterSep := false
	for _, arg := range args {
		if afterSep {
			if arg == "null" {
				return true, ""
			}
			return false, "virtual server " + arg
		}
		if arg == "--" {
			afterSep = true
			continue
		}
		if arg == "-h" || arg == "--help" || arg == "--version" {
			return false, "help or version"
		}
	}
	return true, ""
}

func cleanReproEnv(env []string) []string {
	dir := os.Getenv(reproDirEnv)
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, reproDirEnv+"=") || strings.HasPrefix(kv, reproZigEnv+"=") {
			continue
		}
		if dir != "" && strings.HasPrefix(kv, "PATH=") {
			parts := filepath.SplitList(strings.TrimPrefix(kv, "PATH="))
			parts = slices.DeleteFunc(parts, func(p string) bool { return p == dir })
			out = append(out, "PATH="+strings.Join(parts, string(os.PathListSeparator)))
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (o options) forwardFlags() []string {
	var flags []string
	if o.json {
		flags = append(flags, "--trace=json")
	} else if o.trace {
		flags = append(flags, "--trace")
	}
	if o.local {
		flags = append(flags, "--local")
	}
	if o.names != "" {
		flags = append(flags, "--workers="+o.names)
	}
	if o.via != "" {
		flags = append(flags, "--via="+o.via)
	}
	return flags
}

func (o options) reproTrace(msg string) {
	if o.trace && !o.json {
		fmt.Fprintf(os.Stderr, "gust: reprotest %s\n", msg)
	}
}

func runReprotest(ctx context.Context, opts options, args []string) int {
	exe, err := traditional.LookupTool("reprotest")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 127
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = cleanReproEnv(os.Environ())

	if opts.bypass {
		opts.reproTrace("pass through")
		return run(cmd)
	}
	if ok, reason := reprotestEligible(args); !ok {
		opts.reproTrace("pass through: " + reason)
		return run(cmd)
	}

	tradOpts := traditional.Options{Trace: opts.trace, Local: opts.local, NoCache: opts.bypass}
	dir, err := traditional.PrepareCompilerShims(cmd, tradOpts)
	if err != nil {
		opts.reproTrace("pass through: " + err.Error())
		return run(cmd)
	}
	basePath := traditional.CleanPath()
	created := false
	if dir == "" {
		dir, err = os.MkdirTemp("", "gust-cc-")
		if err != nil || !filepath.IsAbs(dir) || strings.ContainsAny(dir, ":\r\n") {
			if dir != "" {
				os.RemoveAll(dir)
			}
			opts.reproTrace("pass through: cannot prepare wrapper directory")
			return run(cmd)
		}
		created = true
	}
	defer os.RemoveAll(dir)
	cmd.Env = cleanReproEnv(cmd.Env)

	self, selfErr := os.Executable()
	wrapped := 0
	if selfErr == nil && filepath.IsAbs(self) {
		cacheDir, cacheErr := store.UserDir()
		if cacheErr != nil {
			cacheDir = ""
		}
		// Keep explicit `gust` invocations inside reprotest on the same trace
		// mode and cache directory (when unset) as the outer `gust reprotest`.
		if opts.json {
			cmd.Env = append(cmd.Env, "GUST_TRACE=json")
		} else if opts.trace {
			cmd.Env = append(cmd.Env, "GUST_TRACE=1")
		}
		if cacheDir != "" && os.Getenv("GUST_CACHE_DIR") == "" {
			cmd.Env = append(cmd.Env, "GUST_CACHE_DIR="+cacheDir)
		}
		quotedSelf := traditional.ShellQuote(self)
		var flagParts []string
		for _, f := range opts.forwardFlags() {
			flagParts = append(flagParts, traditional.ShellQuote(f))
		}
		flagStr := strings.Join(flagParts, " ")
		if flagStr != "" {
			flagStr += " "
		}

		// Wrap zig so both `reprotest 'zig build ...'` and
		// `reprotest 'gust zig build ...'` run through Gust without recursion.
		if zigExe, err := traditional.LookupTool(getenv("GUST_ZIG", "zig")); err == nil && filepath.IsAbs(zigExe) && filepath.Dir(zigExe) != dir {
			quotedZig := traditional.ShellQuote(zigExe)
			var body strings.Builder
			body.WriteString("if [ -n \"${GUST_INTERNAL_ZIG:-}\" ]; then\n")
			fmt.Fprintf(&body, "    exec %s \"$@\"\n", quotedZig)
			body.WriteString("fi\n")
			fmt.Fprintf(&body, "GUST_ZIG=%s\nexport GUST_ZIG\n", quotedZig)
			if cacheDir != "" {
				fmt.Fprintf(&body, "if [ -z \"${GUST_CACHE_DIR+x}\" ]; then\n    GUST_CACHE_DIR=%s\n    export GUST_CACHE_DIR\nfi\n", traditional.ShellQuote(cacheDir))
			}
			fmt.Fprintf(&body, "exec %s %szig \"$@\"\n", quotedSelf, flagStr)
			if err := traditional.WritePathWrapper(dir, "zig", body.String()); err == nil {
				cmd.Env = append(cmd.Env, reproZigEnv+"="+zigExe)
				wrapped++
			}
		}

		// Wrap cargo/rustc when sccache is available and local mode is off.
		if !opts.local && traditional.HasTool("sccache") {
			var rustFlags []string
			if opts.trace && !opts.json {
				rustFlags = append(rustFlags, "--trace")
			}
			rustFlagStr := strings.Join(rustFlags, " ")
			if rustFlagStr != "" {
				rustFlagStr += " "
			}
			for _, tool := range []string{"cargo", "rustc"} {
				orig, err := traditional.LookupTool(tool)
				if err != nil || !filepath.IsAbs(orig) || filepath.Dir(orig) == dir {
					continue
				}
				body := fmt.Sprintf("exec %s %s%s \"$@\"\n", quotedSelf, rustFlagStr, tool)
				if err := traditional.WritePathWrapper(dir, tool, body); err == nil {
					wrapped++
				}
			}
		}
	}

	if created && wrapped == 0 {
		// Nothing to wrap locally; run reprotest with its original environment.
		cmd.Env = cleanReproEnv(os.Environ())
		return run(cmd)
	}
	if created {
		cmd.Env = append(cmd.Env, "PATH="+dir+":"+basePath)
	}
	cmd.Env = append(cmd.Env, reproDirEnv+"="+dir)
	opts.reproTrace("compiler shims ready")
	return run(cmd)
}

// zigName is the Zig to run. Inside reprotest, the wrapper on PATH is Gust.
func zigName() string {
	if orig := os.Getenv(reproZigEnv); orig != "" && os.Getenv(reproDirEnv) != "" && os.Getenv("GUST_ZIG") == "" {
		return orig
	}
	return getenv("GUST_ZIG", "zig")
}
