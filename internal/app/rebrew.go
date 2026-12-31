package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"gust/internal/traditional"
)

func runRebrew(ctx context.Context, opts options, args []string) int {
	const reason = "Rebrew owns compiler inputs and sandbox"
	path, err := traditional.Lookup("rebrew")
	if err == nil {
		if code, ok := withRebrewWorkers(ctx, opts, "", func(socket string) int {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 5 * time.Second
			cmd.Env = append(os.Environ(), rebrewSocketEnv+"="+socket, rebrewActionSocketEnv+"="+socket)
			return run(cmd)
		}); ok {
			return code
		}
		if opts.json {
			_ = json.NewEncoder(os.Stderr).Encode(map[string]string{
				"event": "rebrew_delegate", "reason": reason,
			})
		} else if opts.trace {
			fmt.Fprintln(os.Stderr, "gust: rebrew: pass through:", reason)
		}
		env := os.Environ()
		if rebrewWorkersDisabled(opts) {
			env = slices.DeleteFunc(env, func(entry string) bool {
				return strings.HasPrefix(entry, rebrewSocketEnv+"=") || strings.HasPrefix(entry, rebrewActionSocketEnv+"=")
			})
		}
		err = syscall.Exec(path, append([]string{path}, args...), env)
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return 127
	}
	return 126
}
