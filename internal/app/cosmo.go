package app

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

	"gust/internal/cosmo"
	"gust/internal/store"
	"gust/internal/traditional"
)

const (
	cosmoLauncher = "gust-cosmo"
	cosmoTraceEnv = "GUST_INTERNAL_COSMO_TRACE"
)

// IsCosmoShim reports whether Gust was invoked via a gust-cosmo launcher symlink.
func IsCosmoShim() bool {
	return filepath.Base(os.Args[0]) == cosmoLauncher
}

// CosmoShim handles compiler invocations forwarded by Make, Ninja, CMake or the
// universal Zig shim for Cosmopolitan drivers.
func CosmoShim(args []string) int {
	if len(args) == 0 {
		return 2
	}
	traceVal := os.Getenv(cosmoTraceEnv)
	opts := options{
		trace: traceVal == "1",
		json:  traceVal == "json",
	}
	exe, err := traditional.LookupClean(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 126
	}
	env := cleanCosmoEnv(os.Environ())
	return execCosmo(context.Background(), opts, exe, args[1:], env)
}

func runCosmo(ctx context.Context, opts options, tool string, args []string) int {
	if opts.names != "" || opts.via != "" {
		fmt.Fprintln(os.Stderr, "gust: --workers and --via select Zig or Cargo workers. Cosmopolitan builds use the local cache.")
		return 2
	}
	exe, err := traditional.LookupClean(tool)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 126
	}
	env := cleanCosmoEnv(traditional.CleanEnv())
	if opts.bypass {
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = env
		return run(cmd)
	}
	return execCosmo(ctx, opts, exe, args, env)
}

func execCosmo(ctx context.Context, opts options, exe string, args, env []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	cache, err := store.UserDir()
	if err != nil {
		return fallbackCosmo(ctx, opts, dir, exe, args, env, err)
	}
	s, err := store.Open(cache)
	if err != nil {
		return fallbackCosmo(ctx, opts, dir, exe, args, env, err)
	}
	code, out := cosmo.Run(ctx, s, dir, exe, args, env, os.Stdin, os.Stdout, os.Stderr)
	reportCosmo(opts, filepath.Base(exe), out)
	return code
}

func fallbackCosmo(ctx context.Context, opts options, dir, exe string, args, env []string, err error) int {
	reportCosmo(opts, filepath.Base(exe), cosmo.Outcome{Event: "pass", Name: filepath.Base(exe), Reason: err.Error()})
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Env = env
	return run(cmd)
}

func reportCosmo(opts options, command string, out cosmo.Outcome) {
	if out.CacheMsg != "" {
		emitCosmoEvent(opts, event{Event: "cache", Command: command, Name: out.Name, Reason: out.CacheMsg})
	}
	emitCosmoEvent(opts, event{
		Event:    out.Event,
		Key:      out.Key,
		Command:  command,
		Name:     out.Name,
		Cached:   out.Event == "hit",
		Duration: out.Duration.Milliseconds(),
		Reason:   out.Reason,
	})
}

func emitCosmoEvent(opts options, e event) {
	if opts.json {
		if data, err := json.Marshal(e); err == nil {
			_, _ = os.Stderr.Write(append(data, '\n'))
		}
		return
	}
	if !opts.trace {
		return
	}
	d := time.Duration(e.Duration) * time.Millisecond
	switch e.Event {
	case "hit", "local":
		note := ""
		if e.Reason != "" {
			note = "   " + e.Reason
		}
		fmt.Fprintf(os.Stderr, "gust: %-9s %.12s   %s %s   %s%s\n", e.Event, e.Key, e.Command, e.Name, d, note)
	default:
		fmt.Fprintf(os.Stderr, "gust: %-9s %s\n", e.Event, e.Reason)
	}
}

func cleanCosmoEnv(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return strings.HasPrefix(kv, cosmoTraceEnv+"=")
	})
}

// usesCosmo reports whether a build can call one of Cosmopolitan's compilers.
// CMake stores its launcher, so other projects must not get one for nothing.
func usesCosmo(args []string) bool {
	named := slices.ContainsFunc(append([]string{os.Getenv("CC"), os.Getenv("CXX")}, args...), func(s string) bool {
		return strings.Contains(s, "cosmo")
	})
	return named || slices.ContainsFunc(cosmo.Drivers, func(name string) bool {
		_, err := traditional.LookupClean(name)
		return err == nil
	})
}

// prepareCosmoWrapper creates a temporary symlink named gust-cosmo pointing to
// the running Gust executable for Make, Ninja and CMake builds.
func prepareCosmoWrapper() (string, func(), error) {
	exe, err := os.Executable()
	if err != nil {
		return "", func() {}, err
	}
	dir, err := os.MkdirTemp("", "gust-cosmo-")
	if err != nil {
		return "", func() {}, err
	}
	link := filepath.Join(dir, cosmoLauncher)
	if err := os.Symlink(exe, link); err != nil {
		os.RemoveAll(dir)
		return "", func() {}, err
	}
	return link, func() { _ = os.RemoveAll(dir) }, nil
}
