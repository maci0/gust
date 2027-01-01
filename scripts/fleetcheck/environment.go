package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"gust/internal/fleet"
	"gust/scripts/internal/zigcheck"
)

func configuration(live bool, names string) (fleet.Config, error) {
	return zigcheck.Configuration(live, names)
}

func (s *suite) setup() error {
	if err := zigcheck.Setup(s.root, s.zig); err != nil {
		return err
	}
	// Copy authored fixture inputs only (never checkout, outputs, or caller cache).
	data, err := os.ReadFile("examples/zig/build.zig")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.project, "build.zig"), data, 0600); err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(s.project, "src"), os.DirFS("examples/zig/src")); err != nil {
		return err
	}
	return nil
}

func (s *suite) environment(cache string, fail bool) ([]string, error) {
	return zigcheck.Environment(s.root, s.zig, s.runtime, cache, s.cfg, s.live, fail)
}

func (s *suite) command(ctx context.Context, env []string, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = s.project
	cmd.Env = env
	// Give Gust a chance to close its worker pipes and reap its children.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}
