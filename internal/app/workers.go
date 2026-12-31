package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"gust/internal/delta"
	"gust/internal/fleet"
	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

// distcc runs the absolute Gust executable as its SSH transport. Only this
// process owns the remote byte stream. No output may precede the protocol.
func serveDistcc(ctx context.Context, args []string) int {
	self, err := os.Executable()
	if err != nil || os.Getenv("DISTCC_SSH") != self {
		fmt.Fprintln(os.Stderr, "gust: invalid distcc transport selection")
		return 2
	}
	c, err := fleet.Load("", "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd, err := c.DistccSession(ctx, args, os.Getenv("GUST_DISTCCD"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2
	}
	if os.Getenv("GUST_INTERNAL_DISTCC_TRACE") == "1" || os.Getenv("GUST_TRACE") == "1" {
		fmt.Fprintln(os.Stderr, "gust: distcc   connecting to", args[0])
	}
	return run(cmd)
}

func serve(ctx context.Context) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	s, err := store.Open(home + "/.cache/gust/worker")
	if err == nil {
		err = worker.Serve(ctx, s, os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust worker:", err)
		return 1
	}
	return 0
}

// patchBinary reconstructs a new worker executable from a local predecessor
// and a binary delta streamed on stdin. The bootstrap shell still verifies the
// final output SHA-256 before moving it into place.
func patchBinary(args []string) int {
	if len(args) == 1 && args[0] == "--probe" {
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "gust patch: expected <base> <out>")
		return 2
	}
	base, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust patch:", err)
		return 1
	}
	patch, err := io.ReadAll(io.LimitReader(os.Stdin, delta.MaxBytes+1))
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust patch:", err)
		return 1
	}
	if len(patch) > delta.MaxBytes {
		fmt.Fprintln(os.Stderr, "gust patch: patch exceeds size limit")
		return 1
	}
	out, err := delta.Decode(base, patch, -1)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust patch:", err)
		return 1
	}
	if err := os.WriteFile(args[1], out, 0700); err != nil {
		fmt.Fprintln(os.Stderr, "gust patch:", err)
		return 1
	}
	return 0
}

func workers(ctx context.Context, opts options, args []string) int {
	action := "list"
	if len(args) > 0 {
		action = args[0]
		args = args[1:]
	}
	if action != "set" && len(args) != 0 {
		fmt.Fprintln(os.Stderr, "gust: unexpected worker arguments")
		return 2
	}
	if action == "set" {
		if len(args) == 0 {
			fmt.Fprintln(os.Stderr, "gust: workers set needs at least one gust- session")
			return 2
		}
		opts.names = strings.Join(args, ",")
	}
	config, err := fleet.Load(opts.names, opts.via)
	if action == "clear" {
		config = fleet.Config{}
		err = nil
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2
	}
	switch action {
	case "list":
	case "set", "clear":
		if err := config.Save(); err != nil {
			fmt.Fprintln(os.Stderr, "gust:", err)
			return 1
		}
	case "check":
		if len(config.Workers) == 0 {
			fmt.Fprintln(os.Stderr, "gust: no workers configured")
			return 1
		}
		return check(ctx, config)
	default:
		fmt.Fprintln(os.Stderr, "gust: expected workers list, set, check or clear")
		return 2
	}
	if len(config.Workers) == 0 {
		fmt.Println("No workers configured. Compiling locally.")
		return 0
	}
	via := config.Via
	if via == "" {
		via = "local"
	}
	fmt.Printf("%-24s  %s\n", "WORKER", "SORTIE HOST")
	for _, name := range config.Workers {
		fmt.Printf("%-24s  %s\n", name, via)
	}
	return 0
}

func check(ctx context.Context, c fleet.Config) int {
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "gust:", err); return 1 }
	path, err := store.UserDir()
	if err != nil {
		return fail(err)
	}
	s, err := store.Open(path)
	if err != nil {
		return fail(err)
	}
	exe, err := exec.LookPath(getenv("GUST_ZIG", "zig"))
	if err != nil {
		return fail(err)
	}
	t, err := zig.Discover(ctx, exe, s.Dir)
	if err != nil {
		return fail(err)
	}
	id, err := t.Fingerprint(s.Dir)
	if err != nil {
		return fail(err)
	}
	pool := fleet.New(ctx, c, s, t, id)
	defer pool.Close()
	fmt.Printf("%-24s  %-8s  %s\n", "WORKER", "STATUS", "COMPILER")
	code := 0
	for i, err := range pool.Check() {
		if err != nil {
			fmt.Printf("%-24s  %-8s  %s\n", c.Workers[i], "failed", err)
			code = 1
			continue
		}
		fmt.Printf("%-24s  %-8s  Zig %s  %.12s\n", c.Workers[i], "ready", t.Version, id)
	}
	return code
}
