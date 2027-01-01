package traditional

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"gust/internal/linker"
)

const (
	linkShim    = "gust-link-driver"
	linkWrapper = "GUST_INTERNAL_LINK_WRAPPER"
	linkTrace   = "GUST_INTERNAL_LINK_TRACE"
)

// Use the existing Zig and script launcher protocol. Only opted-in builds
// need to classify a driver's actual arguments before the automatic wrapper.
func (c *compiler) installLinkShim(cmd *exec.Cmd, opts Options, executable func() (string, error)) (string, error) {
	exe, err := executable()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "gust-linker-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, linkShim)
	if err := os.Symlink(exe, path); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	trace := ""
	if opts.TraceJSON {
		trace = "json"
	} else if opts.Trace {
		trace = "1"
	}
	cmd.Env = append(cmd.Env, linkWrapper+"="+c.program, linkTrace+"="+trace)
	c.program, c.label = path, "native linker policy"
	return dir, nil
}

func IsLinkShim() bool { return filepath.Base(os.Args[0]) == linkShim }

func LinkShim(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return 2
	}
	wrapper, trace := os.Getenv(linkWrapper), os.Getenv(linkTrace)
	os.Unsetenv(linkWrapper)
	os.Unsetenv(linkTrace)
	driver, err := exec.LookPath(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 127
	}
	opts := linker.Options{Trace: trace == "1", TraceJSON: trace == "json"}
	if code, handled := linker.Run(ctx, driver, args[1:], opts); handled {
		return code
	}
	if wrapper != "" {
		err = syscall.Exec(wrapper, append([]string{wrapper}, args...), os.Environ())
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			fmt.Fprintln(os.Stderr, "gust:", err)
			return 126
		}
	}
	err = syscall.Exec(driver, args, os.Environ())
	fmt.Fprintln(os.Stderr, "gust:", err)
	return 126
}
