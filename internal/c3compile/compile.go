package c3compile

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gust/internal/store"
)

// Match the normal success message without buffering arbitrary compiler output.
type Expected struct{ Text string }

func (w *Expected) Write(b []byte) (int, error) {
	if strings.HasPrefix(w.Text, string(b)) {
		w.Text = w.Text[len(b):]
	} else {
		w.Text = "\x00unexpected"
	}
	return len(b), nil
}

func (p Plan) Compile(ctx context.Context, s *store.Store, duration *time.Duration) (store.Result, error) {
	var empty store.Result
	dir, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "c3-")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(dir)
	compiler := filepath.Join(dir, "c3c")
	if err := s.Install(Compiler(), compiler); err != nil {
		return empty, err
	}
	work := filepath.Join(dir, "work")
	if err := s.Stage(p.Files, work); err != nil {
		return empty, err
	}
	var checked Plan
	for _, f := range p.Files {
		if err := checked.addSource(work, f.Path); err != nil {
			return empty, err
		}
	}
	if !slices.Equal(checked.Files, p.Files) {
		return empty, changed
	}
	args := []string{"--unshare-all", "--die-with-parent", "--ro-bind", compiler, "/c3c", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--bind", work, "/src", "--chdir", "/src", "--clearenv"}
	if p.Epoch != "" {
		args = append(args, "--setenv", "SOURCE_DATE_EPOCH", p.Epoch)
	}
	args = append(args, "--", "/c3c")
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", append(args, p.Args...)...)
	cmd.Env = []string{"LC_ALL=C"}
	stdout, stderr := Expected{p.Message}, Expected{}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err = cmd.Run()
	*duration = time.Since(start)
	if err != nil || stdout.Text != "" || stderr.Text != "" {
		return empty, errors.New("C3 worker failed or emitted diagnostics")
	}
	return p.Capture(s, work, []byte(p.Message))
}

// Stream keeps the original compiler output visible on a local miss.
func (p Plan) Stream(cmd *exec.Cmd) func() bool {
	stdout, stderr := Expected{p.Message}, Expected{}
	cmd.Stdout, cmd.Stderr = io.MultiWriter(os.Stdout, &stdout), io.MultiWriter(os.Stderr, &stderr)
	return func() bool { return stdout.Text == "" && stderr.Text == "" }
}
