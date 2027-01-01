package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"gust/internal/traditional"
)

// JVM build tools own compiler selection, plugins and shared output caches.
func runJVM(ctx context.Context, opts options, name string, args []string) int {
	if err := traditional.Enter(name); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	exe, err := traditional.Lookup(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return 127
		}
		return 126
	}
	outerCPP()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = traditional.CleanEnv()
	(&build{opts: opts}).report(event{Event: "pass", Command: name, Reason: name + " controls JVM compilation and caching"})
	return run(cmd)
}
