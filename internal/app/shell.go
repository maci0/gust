package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/traditional"
)

const shellDirEnv = "GUST_INTERNAL_SHELL_DIR"

var shellTools = []string{
	"zig",
	"make", "ninja", "cmake", "cargo", "rustc",
	"cc", "c++", "gcc", "g++", "clang", "clang++",
}

var knownShells = []string{
	"sh", "bash", "zsh", "dash", "ash", "ksh", "mksh",
	"fish", "csh", "tcsh", "nu", "elvish",
}

func isShell(arg string) bool {
	if arg == "" || strings.HasPrefix(arg, "-") {
		return false
	}
	base := filepath.Base(arg)
	if slices.Contains(knownShells, base) {
		return true
	}
	data, err := os.ReadFile("/etc/shells")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == arg || (!strings.ContainsRune(arg, '/') && filepath.Base(line) == arg) {
			return true
		}
	}
	return false
}

func removePathDir(pathVal, dir string) string {
	if dir == "" || pathVal == "" {
		return pathVal
	}
	parts := filepath.SplitList(pathVal)
	parts = slices.DeleteFunc(parts, func(entry string) bool { return entry == dir })
	return strings.Join(parts, string(os.PathListSeparator))
}

func cleanShellDir(dir string) {
	if dir == "" {
		return
	}
	if val, ok := os.LookupEnv("PATH"); ok {
		os.Setenv("PATH", removePathDir(val, dir))
	}
}

func cleanShellEnv() {
	if dir := os.Getenv(shellDirEnv); dir != "" {
		cleanShellDir(dir)
		os.Unsetenv(shellDirEnv)
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func prepareShellEnv(env []string, dir string) []string {
	parentShell := os.Getenv(shellDirEnv)
	parentTrad := os.Getenv("GUST_INTERNAL_TRAD_DIR")
	out := make([]string, 0, len(env)+2)
	var pathVal string
	hasPath := false
	for _, kv := range env {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if key == shellDirEnv || strings.HasPrefix(key, "GUST_INTERNAL_TRAD_") {
			continue
		}
		if key == "PATH" {
			hasPath = true
			pathVal = removePathDir(val, parentShell)
			pathVal = removePathDir(pathVal, parentTrad)
			continue
		}
		out = append(out, kv)
	}
	if dir != "" {
		if pathVal != "" {
			pathVal = dir + string(os.PathListSeparator) + pathVal
		} else {
			pathVal = dir
		}
		out = append(out, "PATH="+pathVal, shellDirEnv+"="+dir)
	} else if hasPath {
		out = append(out, "PATH="+pathVal)
	}
	return out
}

func runShell(opts options, shell string, args []string) int {
	exe, err := exec.LookPath(shell)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 127
	}
	if opts.bypass {
		cmd := exec.Command(exe, args...)
		cmd.Env = prepareShellEnv(os.Environ(), "")
		return run(cmd)
	}
	self, err := os.Executable()
	if err != nil || !filepath.IsAbs(self) {
		fmt.Fprintln(os.Stderr, "gust: cannot locate executable for shell shims")
		return 126
	}
	dir, err := os.MkdirTemp("", "gust-shell-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	defer os.RemoveAll(dir)
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, ":\r\n") {
		fmt.Fprintln(os.Stderr, "gust: cannot place shell shims in temporary directory")
		return 126
	}
	var commonFlags []string
	if opts.json {
		commonFlags = append(commonFlags, "--trace=json")
	} else if opts.trace {
		commonFlags = append(commonFlags, "--trace")
	}
	if opts.local {
		commonFlags = append(commonFlags, "--local")
	}
	var zigFlags []string
	if opts.names != "" {
		zigFlags = append(zigFlags, "--workers="+opts.names)
	}
	if opts.via != "" {
		zigFlags = append(zigFlags, "--via="+opts.via)
	}
	count := 0
	for _, tool := range shellTools {
		probe := tool
		if tool == "zig" {
			probe = getenv("GUST_ZIG", "zig")
		}
		if _, err := exec.LookPath(probe); err != nil {
			continue
		}
		var b strings.Builder
		b.WriteString("#!/bin/sh\nexec ")
		b.WriteString(shellQuote(self))
		b.WriteString(" __shell-exec --dir=")
		b.WriteString(shellQuote(dir))
		for _, f := range commonFlags {
			b.WriteByte(' ')
			b.WriteString(shellQuote(f))
		}
		if tool == "zig" || tool == "cargo" {
			for _, f := range zigFlags {
				b.WriteByte(' ')
				b.WriteString(shellQuote(f))
			}
		}
		b.WriteString(" -- ")
		b.WriteString(shellQuote(tool))
		b.WriteString(" \"$@\"\n")
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(b.String()), 0700); err != nil {
			fmt.Fprintln(os.Stderr, "gust:", err)
			return 126
		}
		count++
	}
	// If no supported tools are installed on PATH, run the shell untouched.
	envDir := dir
	if count == 0 {
		envDir = ""
	}
	// Do not bind the shell to ctx: Ctrl-C must reach the shell itself
	// rather than causing gust to kill an interactive session.
	cmd := exec.Command(exe, args...)
	cmd.Env = prepareShellEnv(os.Environ(), envDir)
	return run(cmd)
}

func shellExec(ctx context.Context, args []string) int {
	var dir string
	var opts options
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			i++
			break
		}
		if val, ok := strings.CutPrefix(arg, "--dir="); ok {
			dir = val
		} else if val, ok := strings.CutPrefix(arg, "--workers="); ok {
			opts.names = val
		} else if val, ok := strings.CutPrefix(arg, "--via="); ok {
			opts.via = val
		} else {
			switch arg {
			case "--trace":
				opts.trace = true
			case "--trace=json":
				opts.json = true
			case "--local":
				opts.local = true
			case "--no-cache":
				opts.bypass = true
			default:
				fmt.Fprintln(os.Stderr, "gust: unexpected shell shim option", arg)
				return 2
			}
		}
		i++
	}
	if i >= len(args) {
		fmt.Fprintln(os.Stderr, "gust: missing tool in shell shim")
		return 2
	}
	cleanShellDir(dir)
	cleanShellEnv()
	tool := args[i]
	toolArgs := args[i+1:]
	if tool == "zig" {
		exe, err := exec.LookPath(getenv("GUST_ZIG", "zig"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "gust:", err)
			return 127
		}
		return runZig(ctx, opts, exe, toolArgs)
	}
	if tool == "cargo" {
		return runCargo(ctx, opts, toolArgs)
	}
	return traditional.Run(ctx, tool, toolArgs, traditional.Options{
		Trace:   opts.trace,
		Local:   opts.local,
		NoCache: opts.bypass,
	})
}
