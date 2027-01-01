package harecompile

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gust/internal/store"
)

func (a Action) command(toolDir, inputs, outputs string) []string {
	args := []string{"--unshare-all", "--die-with-parent", "--clearenv", "--setenv", "LC_ALL", "C",
		"--setenv", "LD_LIBRARY_PATH", "/tools", "--ro-bind", toolDir, "/tools",
		"--ro-bind", filepath.Join(toolDir, filepath.Base(loader)), loader,
		"--ro-bind", inputs, "/in", "--bind", outputs, "/out", "--chdir", "/in"}
	if a.Epoch != "" {
		args = append(args, "--setenv", "SOURCE_DATE_EPOCH", a.Epoch)
	}
	if a.Stage == "qbe" {
		return append(args, "--", "/tools/qbe", "-t", "amd64_sysv", "-o", "/out/module.s", "/in/input.ssa")
	}
	args = append(args, "--ro-bind", filepath.Join(inputs, "src"), "/src")
	cmd := []string{"--", "/tools/harec", "-a", "x86_64"}
	if a.Namespace != "" {
		cmd = append(cmd, "-N", a.Namespace)
	}
	cmd = append(cmd, "-M", "/src/", "-o", "/out/module.ssa", "-t", "/out/types.td")
	for _, f := range a.Files {
		if name, ok := strings.CutPrefix(f.Path, "td/"); ok {
			args = append(args, "--setenv", "HARE_TD_"+name, "/in/"+f.Path)
		} else {
			cmd = append(cmd, "/"+f.Path)
		}
	}
	return append(args, cmd...)
}

// Any diagnostics belong to the original tool. Retry on the client so that
// source names, stream ordering and exit status come from the real invocation.
func (a Action) Compile(ctx context.Context, tools string, s *store.Store, duration *time.Duration) (store.Result, error) {
	var result store.Result
	work, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "hare-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(work)
	in, out := filepath.Join(work, "in"), filepath.Join(work, "out")
	if err := errors.Join(s.Stage(a.Files, in), os.Mkdir(out, 0700)); err != nil {
		return result, err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", a.command(tools, in, out)...)
	cmd.Env = []string{"LC_ALL=C"}
	var messages messageCount
	cmd.Stdout, cmd.Stderr = &messages, &messages
	start := time.Now()
	err = cmd.Run()
	*duration = time.Since(start)
	if err != nil || messages != 0 {
		return result, errors.New("Hare worker compiler failed or produced messages")
	}
	result.Files, err = s.Capture(out)
	return result, errors.Join(err, a.CheckResult(result))
}

type messageCount int

func (n *messageCount) Write(b []byte) (int, error) { *n += messageCount(len(b)); return len(b), nil }
