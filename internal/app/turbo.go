package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"gust/internal/traditional"
)

func turboBuild(args []string) bool {
	return len(args) != 0 && (args[0] == "run" || args[0] == "build")
}

func runTurbo(ctx context.Context, opts options, args []string) int {
	if err := traditional.Enter("turbo"); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	if !turboBuild(args) {
		outerCPP()
		return turboCommand(ctx, opts, args, traditional.Options{})
	}
	return runCPP(ctx, opts, "turbo", args)
}

func turboCommand(ctx context.Context, opts options, args []string, o traditional.Options) int {
	exe, err := traditional.Lookup("turbo")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 127
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = traditional.CleanEnv()
	reason := "native compiler route unavailable or explicitly configured"
	switch {
	case opts.bypass:
		reason = "--no-cache"
	case !turboBuild(args):
		reason = "only turbo run and turbo build wrap native compilers"
	case o.CPPLauncher != "":
		dir, err := traditional.TaskShims(cmd, o.CPPLauncher, o.CPPSocket)
		if err != nil {
			reason = err.Error()
		} else if dir == "" {
			reason = "compilers absent or already wrapped"
		} else {
			defer os.RemoveAll(dir)
			cmd.Env = append(cmd.Env, "PATH="+dir+":"+traditional.CleanPath())
			return run(cmd)
		}
	}
	(&build{opts: opts}).report(event{Event: "pass", Command: "turbo", Reason: reason})
	return run(cmd)
}
