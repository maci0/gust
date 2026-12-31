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

	"gust/internal/traditional"
)

func runRebrew(ctx context.Context, opts options, args []string) int {
	const reason = "Rebrew owns compiler inputs and sandbox"
	path, err := traditional.Lookup("rebrew")
	if err == nil {
		if !opts.local && !opts.bypass && os.Getenv("GUST_REBREW") == "sortie" {
			if code, ok := runRebrewWorkers(ctx, opts, path, args); ok {
				return code
			}
		}
		if opts.json {
			_ = json.NewEncoder(os.Stderr).Encode(map[string]string{
				"event": "rebrew_delegate", "reason": reason,
			})
		} else if opts.trace {
			fmt.Fprintln(os.Stderr, "gust: rebrew: pass through:", reason)
		}
		env := os.Environ()
		if opts.local || opts.bypass || os.Getenv("GUST_ROUTE") == "local" {
			env = slices.DeleteFunc(env, func(entry string) bool { return strings.HasPrefix(entry, rebrewSocketEnv+"=") })
		}
		err = syscall.Exec(path, append([]string{path}, args...), env)
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return 127
	}
	return 126
}
