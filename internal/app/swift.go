package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"gust/internal/traditional"
)

func runSwift(ctx context.Context, opts options, name string, args []string) int {
	if err := traditional.Enter(name); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	reason := "Swift controls its toolchain, generated files and compiler diagnostics"
	if name == "xcodebuild" {
		reason = "Xcode controls the Apple SDK, build settings and signing"
	}
	(&build{opts: opts}).report(event{Event: "pass", Command: name, Reason: reason})
	exe, err := traditional.Lookup(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 127
	}
	// Generated build plans must never retain an enclosing Make's aliases.
	outerCPP()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = traditional.CleanEnv()
	return run(cmd)
}
