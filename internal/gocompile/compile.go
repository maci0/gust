package gocompile

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gust/internal/store"
)

func (a Action) command() []string {
	args := []string{"/tools/" + a.Tool, "-o", "/out/artifact", "-p", a.Package, "-trimpath", "/src=>" + a.Trim + ";/out=>"}
	if a.Tool == "compile" {
		args = append(args, "-lang="+a.Language, "-goversion", a.GoVersion, "-buildid", a.BuildID, "-nolocalimports", "-importcfg", "/importcfg", "-pack")
		if a.Concurrency > 0 {
			args = append(args, "-c="+strconv.Itoa(a.Concurrency))
		}
		if a.Embeds != "" {
			args = append(args, "-embedcfg", "/embedcfg")
		}
		if a.AssemblyHeader {
			args = append(args, "-symabis", "/symabis", "-asmhdr", "/out/go_asm.h")
		} else {
			args = append(args, "-complete")
		}
	} else {
		args = append(args, "-I", "/headers", "-D", "GOOS_linux", "-D", "GOARCH_amd64", "-D", "GOAMD64_"+a.AMD64)
		if a.GenSymabis {
			args = append(args, "-gensymabis")
		}
	}
	for _, f := range a.Files {
		if strings.HasPrefix(f.Path, "src/") {
			args = append(args, "/"+f.Path)
		}
	}
	return args
}

func (a Action) Compile(ctx context.Context, tools string, s *store.Store, elapsed *time.Duration) (result store.Result, err error) {
	dir, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "go-job-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	root, output := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := s.Stage(a.Files, root); err != nil {
		return result, err
	}
	for _, mount := range []string{output, root + "/dev", root + "/proc", root + "/tools", root + "/out"} {
		if err := os.Mkdir(mount, 0700); err != nil {
			return result, err
		}
	}
	for name, data := range map[string]string{"importcfg": a.Imports, "embedcfg": a.Embeds} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			return result, err
		}
	}
	args := []string{"--unshare-all", "--die-with-parent", "--ro-bind", root, "/", "--dev", "/dev",
		"--proc", "/proc", "--ro-bind", tools, "/tools", "--bind", output, "/out", "--chdir", "/src"}
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", append(args, a.command()...)...)
	cmd.Env = []string{"GOOS=linux", "GOARCH=amd64", "GOAMD64=" + a.AMD64, "GOEXPERIMENT=" + a.Experiment}
	if a.Epoch != "" {
		cmd.Env = append(cmd.Env, "SOURCE_DATE_EPOCH="+a.Epoch)
	}
	start := time.Now()
	messages, err := cmd.CombinedOutput()
	*elapsed = time.Since(start)
	if err != nil || len(messages) != 0 {
		// The unmodified local command owns all diagnostics.
		return result, errors.New("Go tool failed or emitted diagnostics")
	}
	result.Files, err = s.Capture(output)
	if err != nil {
		return result, err
	}
	return result, a.CheckResult(result)
}
