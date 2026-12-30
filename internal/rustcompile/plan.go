package rustcompile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"gust/internal/store"
)

func Plan(ctx context.Context, t Tool, dir string, p Invocation, env []string) (Action, error) {
	a := Action{ToolID: t.ID, Dir: dir, Compiler: t.Exe, Interpreter: t.Interpreter, Args: p.Args}
	if !absolute(dir) || !below(p.Source, dir) {
		return a, errors.New("crate source outside working directory")
	}
	libs, err := t.libraries(ctx, env)
	if err != nil {
		return a, err
	}
	a.Libraries = libs
	tmp, err := os.MkdirTemp("", "gust-rust-deps-")
	if err != nil {
		return a, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "inputs.d")
	args := slices.Clone(p.Args)
	args[p.emit] = "--emit=dep-info=" + path
	cmd := exec.CommandContext(ctx, t.Exe, args...)
	cmd.Dir, cmd.Env = dir, env
	if err := cmd.Run(); err != nil {
		return a, errors.New("Rust dependency scan failed")
	}
	deps, err := readDependencies(path, dir)
	if err != nil {
		return a, err
	}
	a.Env = deps.env
	for _, v := range a.Env {
		if !shareVariable(v, dir) {
			return a, fmt.Errorf("compile-time environment %s is private or unsupported", v.Name)
		}
	}
	for _, lib := range libs {
		deps.paths = append(deps.paths, lib.Path)
	}
	slices.Sort(deps.paths)
	root, err := os.OpenRoot("/")
	if err != nil {
		return a, err
	}
	defer root.Close()
	for _, path := range deps.paths {
		name := strings.TrimPrefix(path, "/")
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path {
			return a, errors.New("Rust input uses a symbolic link")
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return a, errors.New("Rust input is not a regular file")
		}
		f, err := store.Describe(path, name)
		if err != nil {
			return a, err
		}
		a.Files = append(a.Files, f)
	}
	_, err = a.Validate()
	return a, err
}

type dependencies struct {
	paths []string
	env   []Variable
}

// Read the make rules and env-dep comments together. Paths with make
// escaping are currently ineligible because their spelling is ambiguous.
func readDependencies(path, dir string) (dependencies, error) {
	var d dependencies
	in, err := os.Open(path)
	if err != nil {
		return d, err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, store.MaxRecord+1))
	if err != nil || len(data) > store.MaxRecord {
		return d, errors.New("invalid Rust dependency file")
	}
	var phony []string
	var haveRules bool
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" {
			continue
		}
		if entry, ok := strings.CutPrefix(line, "# env-dep:"); ok {
			name, value, set := strings.Cut(entry, "=")
			if !identifier.MatchString(name) {
				return d, errors.New("invalid Rust environment dependency")
			}
			v := Variable{Name: name}
			if set {
				v.Value = &value
			}
			d.env = append(d.env, v)
			continue
		}
		target, inputs, ok := strings.Cut(line, ":")
		if !ok || strings.Contains(target, "\\") || strings.Contains(inputs, "\\") {
			return d, errors.New("unsupported Rust dependency rule")
		}
		paths := strings.Fields(inputs)
		if len(paths) == 0 {
			paths = []string{target}
		} else {
			haveRules = true
		}
		for _, name := range paths {
			if strings.ContainsAny(name, "$#") {
				return d, errors.New("unsupported Rust dependency path")
			}
			if !filepath.IsAbs(name) {
				name = filepath.Join(dir, name)
			}
			if !absolute(name) || !below(name, dir) {
				return d, errors.New("Rust dependency outside crate")
			}
			if inputs == "" {
				phony = append(phony, name)
			} else {
				d.paths = append(d.paths, name)
			}
		}
	}
	slices.Sort(d.paths)
	d.paths = slices.Compact(d.paths)
	slices.Sort(phony)
	if !haveRules || len(d.paths) == 0 || !slices.Equal(d.paths, slices.Compact(phony)) {
		return d, errors.New("incomplete Rust dependency report")
	}
	slices.SortFunc(d.env, func(a, b Variable) int { return strings.Compare(a.Name, b.Name) })
	return d, nil
}

func (a Action) VerifyInputs() error {
	for _, f := range a.Files {
		path := "/" + f.Path
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path {
			return errors.New("Rust input path changed")
		}
		got, err := store.Describe(path, f.Path)
		if err != nil || got != f {
			return errors.New("Rust input contents changed")
		}
	}
	return nil
}

func (a Action) checkDependencies(path string) error {
	d, err := readDependencies(path, a.Dir)
	if err != nil {
		return err
	}
	var inputs []string
	for _, f := range a.Files {
		path := "/" + f.Path
		if below(path, a.Dir) {
			inputs = append(inputs, path)
		}
	}
	if !slices.Equal(d.paths, inputs) || !reflect.DeepEqual(d.env, a.Env) {
		return errors.New("worker Rust dependencies differ from the client scan")
	}
	return nil
}
