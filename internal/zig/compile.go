package zig

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gust/internal/store"
)

func (a Action) Compile(ctx context.Context, t Tool, dir, cache string, s *store.Store) (store.Result, error) {
	args := append([]string(nil), a.Args...)
	args = append(args, "--cache-dir", cache, "--global-cache-dir", t.Global, "--zig-lib-dir", t.Lib)
	if strings.HasPrefix(t.Version, "0.17.") {
		args = append(args, "--build-root", ".")
	}
	args = append(args, "--listen=-")
	cmd := exec.CommandContext(ctx, t.Exe, args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(UpdateExit[:])
	// Never forward worker or launcher credentials to the compiler.
	// Normalize locale and timezone, and forward validated SOURCE_DATE_EPOCH.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LC_ALL=C", "TZ=UTC"}
	if a.SourceDateEpoch != "" {
		cmd.Env = append(cmd.Env, "SOURCE_DATE_EPOCH="+a.SourceDateEpoch)
	}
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
	outputs, err := captureOutputs(s, filepath.Join(cache, "o", report.Digest))
	if err != nil {
		return result, err
	}
	result = store.Result{Reply: reply.Bytes(), Files: outputs}
	return result, nil
}

// captureOutputs captures compiler artifacts from a digest directory while
// omitting LLVM's intermediate <stem>_zcu.o / <stem>_zcu.obj scratch objects
// whenever the corresponding primary artifact is present alongside them.
func captureOutputs(s *store.Store, dir string) ([]store.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	stems := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, "_zcu.o") || strings.HasSuffix(name, "_zcu.obj") {
			continue
		}
		stems[name] = true
		if ext := filepath.Ext(name); ext != "" {
			stem := strings.TrimSuffix(name, ext)
			stems[stem] = true
			if after, ok := strings.CutPrefix(stem, "lib"); ok && after != "" {
				stems[after] = true
			}
		}
	}
	return s.CaptureFiltered(dir, func(rel string) bool {
		if strings.Contains(rel, "/") {
			return false
		}
		for _, suffix := range []string{"_zcu.o", "_zcu.obj"} {
			if stem, ok := strings.CutSuffix(rel, suffix); ok && stems[stem] {
				return true
			}
		}
		return false
	})
}
