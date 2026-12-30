package zig

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/store"
)

func (a Action) Compile(ctx context.Context, t Tool, dir, cache string, s *store.Store) (store.Result, error) {
	args := append([]string(nil), a.Args...)
	if i := slices.Index(args, scriptRoot); i >= 0 {
		args[i] = "-Mroot=" + t.scriptRoot()
	}
	args = append(args, "--cache-dir", cache, "--global-cache-dir", t.Global, "--zig-lib-dir", t.Lib)
	if strings.HasPrefix(t.Version, "0.17.") {
		args = append(args, "--build-root", ".")
	}
	args = append(args, "--listen=-")
	cmd := exec.CommandContext(ctx, t.Exe, args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(UpdateExit[:])
	// Never forward worker or launcher credentials to the compiler.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LC_ALL=C"}
	var reply, diagnostics bytes.Buffer
	cmd.Stdout = &reply
	cmd.Stderr = &diagnostics
	var result store.Result
	if err := cmd.Run(); err != nil {
		return result, fmt.Errorf("zig %s: %w: %.300s", args[0], err, diagnostics.String())
	}
	if diagnostics.Len() != 0 {
		return result, fmt.Errorf("compiler diagnostics: %.300s", diagnostics.String())
	}
	report, err := Parse(reply.Bytes(), a.Version)
	if err != nil {
		return result, err
	}
	if err := a.CheckInputs(report, dir, cache); err != nil {
		return result, err
	}
	outputs, err := s.Capture(filepath.Join(cache, "o", report.Digest))
	if err != nil {
		return result, err
	}
	result = store.Result{Reply: reply.Bytes(), Files: outputs}
	return result, nil
}
