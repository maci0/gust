package rustcompile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gust/internal/store"
)

// Compile uses the original absolute paths in an otherwise empty mount
// namespace. Only the declared files, verified toolchain and output
// directory are visible to rustc.
func (a Action) Compile(ctx context.Context, t Tool, s *store.Store) (store.Result, error) {
	var result store.Result
	p, err := a.Validate()
	if err != nil {
		return result, err
	}
	if a.ToolID != t.ID || a.Interpreter != t.Interpreter {
		return result, errors.New("different Rust toolchain")
	}
	work, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "rust-job-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(work)
	root := filepath.Join(work, "root")
	out := filepath.Join(work, "out")
	if err := s.Stage(a.Files, root); err != nil {
		return result, err
	}
	sysroot := filepath.Dir(filepath.Dir(a.Compiler))
	for _, dir := range []string{out, filepath.Join(root, p.OutDir), filepath.Join(root, sysroot),
		filepath.Join(root, "proc"), filepath.Join(root, "dev"), filepath.Join(root, "gust-runtime", "tmp"),
		filepath.Join(root, filepath.Dir(a.Interpreter))} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return result, err
		}
	}
	for _, lib := range a.Libraries {
		if err := os.Symlink(lib.Path, filepath.Join(root, "gust-runtime", lib.Name)); err != nil {
			return result, err
		}
		if lib.Name == "ld-linux-x86-64.so.2" && lib.Path != a.Interpreter {
			if err := os.Symlink(lib.Path, filepath.Join(root, a.Interpreter)); err != nil {
				return result, err
			}
		}
	}
	args := []string{"--unshare-all", "--die-with-parent", "--ro-bind", root, "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/gust-runtime/tmp",
		"--ro-bind", t.Root, sysroot, "--bind", out, p.OutDir, "--chdir", a.Dir}
	env := []string{"LD_LIBRARY_PATH=/gust-runtime", "LC_ALL=C", "TMPDIR=/gust-runtime/tmp"}
	for _, v := range a.Env {
		if v.Value != nil {
			env = append(env, v.Name+"="+*v.Value)
		}
	}
	// bwrap itself needs its installed host loader. Apply Rust's limited
	// runtime environment after bubblewrap sets up the namespace.
	for _, item := range env {
		name, value, _ := strings.Cut(item, "=")
		args = append(args, "--setenv", name, value)
	}
	args = append(args, "--", a.Compiler)
	args = append(args, p.Args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.Env = []string{"LC_ALL=C"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return result, errors.New("worker Rust compile or isolation failed")
	}
	if err := a.checkDependencies(filepath.Join(out, p.outputNames()[0])); err != nil {
		return result, err
	}
	result.Reply, err = json.Marshal(Reply{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()})
	if err != nil {
		return result, err
	}
	result.Files, err = s.Capture(out)
	if err != nil {
		return result, err
	}
	_, err = a.CheckResult(result)
	return result, err
}
