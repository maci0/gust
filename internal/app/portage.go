package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"gust/internal/traditional"
)

// Portage constructs the ebuild PATH, grants sandbox access to the cache
// and owns package-specific wrapper policy. Never strip its LD_PRELOAD.
func portageEnv(opts options) ([]string, string) {
	env := slices.DeleteFunc(traditional.CleanEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "GUST_PORTAGE=")
	})
	if opts.local || opts.bypass || os.Getenv("GUST_PORTAGE") != "ccache" {
		return env, "Portage controls sandboxed compiler settings"
	}
	for _, key := range []string{"CCACHE_DISABLE", "CCACHE_PREFIX", "CCACHE_PREFIX_CPP", "DISTCC_HOSTS"} {
		if _, ok := os.LookupEnv(key); ok {
			return env, "preserving explicit " + key
		}
	}
	features := os.Getenv("FEATURES")
	for token := range strings.FieldsSeq(features) {
		switch token {
		case "-*", "ccache", "-ccache", "distcc", "icecream":
			return env, "preserving explicit Portage FEATURES"
		}
	}
	if !traditional.HasTool("ccache") {
		return env, "ccache unavailable"
	}
	return append(env, "FEATURES="+strings.TrimSpace(features+" ccache")), "requested Portage ccache feature"
}

func runPortage(ctx context.Context, opts options, args []string) int {
	if err := traditional.Enter("emerge"); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	path, err := traditional.Lookup("emerge")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 126
	}
	outerCPP()
	cmd := exec.CommandContext(ctx, path, args...)
	env, reason := portageEnv(opts)
	cmd.Env = env
	(&build{opts: opts}).report(event{Event: "pass", Command: "emerge", Reason: reason})
	return run(cmd)
}
