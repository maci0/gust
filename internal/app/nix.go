package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"gust/internal/traditional"
)

// A compiler inside the sandbox must be a derivation input. Leave Nix's
// environment, store selection and substitution policy with the caller.
func runNix(opts options, args []string) int {
	path, err := traditional.Lookup("nix")
	if err == nil {
		(&build{opts: opts}).report(event{Event: "pass", Command: "nix", Reason: "Nix controls declared build inputs and substitutions"})
		outerCPP()
		cmd := exec.Command(path, args...)
		cmd.Env = traditional.CleanEnv()
		err = syscall.Exec(path, append([]string{"nix"}, args...), cmd.Environ())
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return 127
	}
	return 126
}
