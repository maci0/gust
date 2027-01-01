package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"gust/internal/traditional"
)

func runRebrew(opts options, args []string) int {
	const reason = "Rebrew owns compiler inputs and sandbox"
	path, err := traditional.Lookup("rebrew")
	if err == nil {
		if opts.json {
			_ = json.NewEncoder(os.Stderr).Encode(map[string]string{
				"event": "rebrew_delegate", "reason": reason,
			})
		} else if opts.trace {
			fmt.Fprintln(os.Stderr, "gust: rebrew: pass through:", reason)
		}
		err = syscall.Exec(path, append([]string{path}, args...), os.Environ())
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return 127
	}
	return 126
}
