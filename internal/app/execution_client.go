package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"gust/internal/traditional"
)

// Native clients select their own execution platforms. Even a startup flag
// can carry credentials, so report only the tool and the delegation reason.
func runExecutionClient(opts options, name string, args []string) int {
	if err := traditional.Enter(name); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	path, err := traditional.Lookup(name)
	if err == nil {
		outerCPP()
		cmd := exec.Command(path, args...)
		cmd.Env = traditional.CleanEnv()
		(&build{opts: opts}).report(event{
			Event: "pass", Command: name,
			Reason: name + " owns execution and caching. Gust workers do not serve the Remote Execution API",
		})
		// Environ resolves the restored PATH over an enclosing Make shim.
		err = syscall.Exec(path, cmd.Args, cmd.Environ())
	}
	fmt.Fprintln(os.Stderr, "gust:", err)
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return 127
	}
	return 126
}
