package cppcompile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gust/internal/compiler"
	"gust/internal/store"
)

var ErrCPU = errors.New("worker CPU is incompatible with this GCC toolchain")
var gccSignal = regexp.MustCompile(`(?m)^(?:[^\n]*: )?(?:internal compiler error: |fatal error: .*terminated with signal )Illegal instruction`)

// image builds the root directory of one job. Links are added last, so no
// write can follow one out of the image.
type image struct {
	root  string
	made  map[string]bool
	links map[string]string
	// private gives the job its own copies, so its image can be writable.
	private bool
}

// physical resolves the parent directories of a path through the job's links.
func (m *image) physical(path string) (string, error) {
	rest := strings.Split(path, "/")
	current := "/"
	for hops := 0; len(rest) > 1; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			current = filepath.Dir(current)
			continue
		}
		next := filepath.Join(current, part)
		target, ok := m.links[next]
		if !ok {
			current = next
			continue
		}
		if hops++; hops > 40 {
			return "", errors.New("too many symbolic links")
		}
		if filepath.IsAbs(target) {
			current = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
	}
	return filepath.Join(current, rest[0]), nil
}

func (m *image) mkdir(dir string) error {
	if m.made[dir] {
		return nil
	}
	m.made[dir] = true
	return os.MkdirAll(filepath.Join(m.root, dir), 0700)
}

func (m *image) empty(path string) error {
	if err := m.mkdir(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(m.root, path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

// input exposes a verified blob. The sandbox mounts the image read-only, so a
// hard link cannot change the store.
func (m *image) input(s *store.Store, f store.File) error {
	path := "/" + f.Path
	if err := m.mkdir(filepath.Dir(path)); err != nil {
		return err
	}
	if !m.private && os.Link(s.Blob(f.Hash), filepath.Join(m.root, path)) == nil {
		return nil
	}
	return s.Install(f, filepath.Join(m.root, path))
}

func (a Action) Compile(ctx context.Context, t Bundle, staged string, s *store.Store, compilerTime *time.Duration) (store.Result, error) {
	var result store.Result
	p, err := a.Validate(t)
	if err != nil {
		return result, err
	}
	work, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "gcc-job-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(work)
	m := &image{root: filepath.Join(work, "root"), made: make(map[string]bool), links: make(map[string]string),
		private: p.Dwo != ""}
	for _, l := range a.Links {
		m.links[l.Path] = l.Target
	}
	for _, l := range a.Links {
		if real, err := m.physical(l.Path); err != nil || real != l.Path {
			return result, errors.New("GCC input link is below another link")
		}
	}
	for _, dir := range append(slices.Clone(a.Dirs), "/gust-toolchain", "/gust-runtime/tmp", "/dev", "/proc") {
		if _, linked := m.links[dir]; linked {
			return result, errors.New("GCC input is both a directory and a link")
		}
		if err := m.mkdir(dir); err != nil {
			return result, err
		}
	}
	for _, f := range a.Files {
		if err := m.input(s, f); err != nil {
			return result, err
		}
	}
	// objcopy replaces the object by a new file when it splits debug data.
	mount := "--ro-bind"
	if m.private {
		mount = "--bind"
	}
	args := []string{"--unshare-all", "--die-with-parent", mount, m.root, "/",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/gust-runtime/tmp", "--ro-bind", staged, "/gust-toolchain"}
	bound := make(map[string]bool)
	for _, file := range append(t.programs(), locale) {
		path, err := m.physical(file)
		if err != nil {
			return result, err
		}
		if err := m.empty(path); err != nil {
			return result, err
		}
		bound[path] = true
		args = append(args, "--ro-bind", filepath.Join(staged, file), path)
	}
	alias := func(path, target string) error {
		real, err := m.physical(path)
		if err != nil || bound[real] {
			return err
		}
		bound[real] = true
		m.links[real] = target
		return nil
	}
	if t.Clang && t.Exe != t.Frontend {
		if err := alias(t.Exe, t.Frontend); err != nil {
			return result, err
		}
	}
	for _, lib := range t.Runtime {
		mounted := filepath.Join("/gust-toolchain", lib.Path)
		if err := alias(filepath.Join("/gust-runtime", lib.Name), mounted); err != nil {
			return result, err
		}
		if lib.Name == filepath.Base(t.Loader) {
			if err := alias(t.Loader, mounted); err != nil {
				return result, err
			}
		}
	}
	out := filepath.Join(work, "outputs")
	if err := os.Mkdir(out, 0700); err != nil {
		return result, err
	}
	outputs := p.outputs()
	produced := make([]string, len(outputs))
	for i, path := range outputs {
		real, err := m.physical(path)
		if err != nil {
			return result, err
		}
		if m.private {
			if err := m.mkdir(filepath.Dir(real)); err != nil {
				return result, err
			}
			produced[i] = filepath.Join(m.root, real)
			continue
		}
		if err := m.empty(real); err != nil {
			return result, err
		}
		file := filepath.Join(out, fmt.Sprint(i))
		produced[i] = file
		if err := os.WriteFile(file, nil, 0600); err != nil {
			return result, err
		}
		args = append(args, "--bind", file, real)
	}
	args = append(args, "--chdir", a.Dir)
	command := a.Args
	if a.Native != nil {
		if err := os.WriteFile(filepath.Join(m.root, "gust-runtime", "native.specs"), []byte(a.Native.specs()), 0400); err != nil {
			return result, err
		}
		command = append([]string{"-specs=/gust-runtime/native.specs"}, command...)
	}
	for path, target := range m.links {
		if err := m.mkdir(filepath.Dir(path)); err != nil {
			return result, err
		}
		if err := os.Symlink(target, filepath.Join(m.root, path)); err != nil {
			return result, err
		}
	}
	env, err := compiler.Environment(work, append([]string{"PATH=/usr/bin:/bin"}, a.Env...))
	if err != nil {
		return result, err
	}
	defer env.Close()
	args = append(args, "--args", "3", "--", t.Exe)
	args = append(args, command...)
	sandbox := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
		cmd.Env = []string{"LC_ALL=C"}
		cmd.ExtraFiles = []*os.File{env}
		return cmd
	}
	if t.Clang {
		digest, err := p.clangDryRun(sandbox())
		if err != nil {
			return result, err
		}
		if digest != a.ClangPlan {
			return result, errors.New("worker Clang driver plan differs from client")
		}
		if _, err := env.Seek(0, 0); err != nil {
			return result, err
		}
	}
	cmd := sandbox()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	finish := func() []byte { return stderr.Bytes() }
	if a.Columns != 0 {
		terminal, end, err := openTerminal(a.Columns)
		if err != nil {
			return result, fmt.Errorf("terminal output: %w", err)
		}
		cmd.Stderr, finish = terminal, end
	}
	start := time.Now()
	err = cmd.Run()
	*compilerTime = time.Since(start)
	messages := finish()
	if err != nil {
		if compiler.SignalILL(err) || gccSignal.Match(messages) {
			return result, ErrCPU
		}
		if line, _, _ := strings.Cut(string(messages), "\n"); strings.HasPrefix(line, "bwrap:") {
			return result, fmt.Errorf("GCC isolation: %.240s", line)
		}
		for line := range strings.SplitSeq(string(messages), "\n") {
			if strings.Contains(line, "error") {
				return result, fmt.Errorf("worker GCC: %.240s", line)
			}
		}
		return result, fmt.Errorf("worker GCC compile failed: %w", err)
	}
	result.Reply, err = json.Marshal(Reply{Stdout: stdout.Bytes(), Stderr: messages})
	if err != nil {
		return result, err
	}
	for i, path := range outputs {
		file := produced[i]
		if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
			return result, errors.New("missing GCC output")
		}
		f, err := store.Describe(file, strings.TrimPrefix(path, "/"))
		if err != nil {
			return result, err
		}
		f.Exec = false
		if err := s.Import(f, file); err != nil {
			return result, err
		}
		result.Files = append(result.Files, f)
	}
	_, err = p.CheckResult(result)
	return result, err
}
