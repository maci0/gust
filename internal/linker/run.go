package linker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

// Run returns handled=false when the caller should keep its existing route.
// The driver path and environment must already be free of PATH shims.
func Run(ctx context.Context, driver string, args []string, opts Options) (int, bool) {
	if !Enabled() {
		return 0, false
	}
	if !opts.Rust {
		if reason := eligible(args); reason != "" {
			if reason != "compile only" {
				opts.Report(driver, "default", reason)
			}
			return 0, false
		}
	}
	for _, key := range []string{"LD", "LD_PRELOAD", "LD_AUDIT", "LDEMULATION", "GNUTARGET", "COMPILER_PATH", "GCC_EXEC_PREFIX", "CCC_OVERRIDE_OPTIONS", "COLLECT_GCC", "LD_RUN_PATH"} {
		if os.Getenv(key) != "" {
			opts.Report(driver, "default", "explicit "+key)
			return 0, false
		}
	}
	setting := os.Getenv("GUST_LINKER")
	if err := Validate(setting); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2, true
	}
	names := Candidates
	if setting != "auto" {
		names = []string{setting}
	}
	for _, name := range names {
		flag, err := Probe(ctx, driver, name)
		switch {
		case ctx.Err() != nil:
			return 130, true
		case errors.Is(err, errDriver):
			opts.Report(driver, "default", err.Error())
			return 0, false
		case err != nil:
			opts.Report(driver, name, err.Error())
			if setting != "auto" {
				fmt.Fprintf(os.Stderr, "gust: GUST_LINKER=%s: %v\n", name, err)
				return 2, true
			}
		default:
			opts.Report(driver, name, "selected")
			return attempt(ctx, driver, args, name, flag, opts), true
		}
	}
	opts.Report(driver, "default", "no verified linker")
	return 0, false
}

func attempt(ctx context.Context, driver string, args []string, name, flag string, opts Options) int {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, driver, append(slices.Clip(args), flag)...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err == nil {
		_, _ = stdout.WriteTo(os.Stdout)
		_, _ = stderr.WriteTo(os.Stderr)
		return 0
	}
	if ctx.Err() != nil {
		return 130
	}
	if status := exitCode(err); status == 130 || status == 143 {
		_, _ = stdout.WriteTo(os.Stdout)
		_, _ = stderr.WriteTo(os.Stderr)
		return status
	}
	opts.Report(driver, "default", "retry after "+name+" failure")
	if opts.Original != nil {
		args = opts.Original
	}
	retry := exec.CommandContext(ctx, driver, args...)
	retry.Stdin, retry.Stdout, retry.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := retry.Run(); err != nil {
		return exitCode(err)
	}
	if !opts.Rust && !opts.TraceJSON {
		fmt.Fprintf(os.Stderr, "gust: warning: %s failed for %s, project linker succeeded\n", name, filepath.Base(driver))
	}
	return 0
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status := exit.Sys().(syscall.WaitStatus); status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exit.ExitCode()
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	return 126
}
