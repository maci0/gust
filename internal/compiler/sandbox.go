package compiler

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// SignalILL recognizes the actual signal and the exit status from Bubblewrap.
func SignalILL(err error) bool {
	var failure *exec.ExitError
	if errors.As(err, &failure) {
		if status, ok := failure.Sys().(syscall.WaitStatus); ok && status.Signal() == syscall.SIGILL {
			return true
		}
		// Bubblewrap forwards a child's signal as an exit status.
		if failure.ExitCode() == 128+int(syscall.SIGILL) {
			return true
		}
	}
	return false
}

// Environment passes compiler settings by descriptor so argument listings do
// not expose their values.
func Environment(work string, env []string) (*os.File, error) {
	args := []string{"--clearenv", "--setenv", "LD_LIBRARY_PATH", "/gust-runtime",
		"--setenv", "LC_ALL", "C", "--setenv", "TMPDIR", "/gust-runtime/tmp"}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		args = append(args, "--setenv", name, value)
	}
	f, err := os.CreateTemp(work, "env-")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.WriteString(strings.Join(args, "\x00") + "\x00"); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func InstallAlias(root, path, target string) error {
	dest := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	if err := os.Symlink(target, dest); err != nil {
		if got, readErr := os.Readlink(dest); readErr != nil || got != target {
			return err
		}
	}
	return nil
}
