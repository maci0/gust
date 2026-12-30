// Package app coordinates a build. The CLI waits for the original build tool
// and propagates its status. A cache failure never turns a failed build green.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gust/internal/store"
	"gust/internal/zig"
)

const help = `gust — give us spare threads

USAGE
  gust [options] zig [arguments...]
  gust version

OPTIONS
  -v, --trace       Show each compiler decision on stderr
      --local       Use only the local compiler and cache
      --no-cache    Run the tool directly
  -h, --help        Show this page

ENVIRONMENT
  GUST_CACHE_DIR    Directory for verified compiler outputs
  GUST_ZIG          Zig executable to use
  GUST_TRACE        Set to 1 to trace compiler decisions

EXAMPLES
  gust zig build                     Build the current project
  gust --trace zig build test        See which tests compiled or hit cache
  gust zig build-obj src/main.zig    Produce an object file
`

type options struct{ trace, local, bypass bool }

type build struct {
	ctx                    context.Context
	cancel                 context.CancelFunc
	handlers               sync.WaitGroup
	opts                   options
	dir                    string
	tool                   zig.Tool
	id                     string
	store                  *store.Store
	hits, local, fallbacks atomic.Int64
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func Main(ctx context.Context, args []string, version, revision string) int {
	trace, _ := strconv.ParseBool(os.Getenv("GUST_TRACE"))
	opts := options{trace: trace}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-h", "--help":
			fmt.Print(help)
			return 0
		case "--version":
			fmt.Printf("gust %s (%s)\n", version, revision)
			return 0
		case "-v", "--trace":
			opts.trace = true
		case "--local":
			opts.local = true
		case "--no-cache":
			opts.bypass = true
		default:
			fmt.Fprintln(os.Stderr, "gust: unknown option", args[0])
			return 2
		}
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "help" {
		fmt.Print(help)
		return 0
	}
	switch args[0] {
	case "version":
		fmt.Printf("gust %s (%s)\n", version, revision)
		return 0
	case "zig":
		exe, err := exec.LookPath(getenv("GUST_ZIG", "zig"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "gust:", err)
			return 127
		}
		return runZig(ctx, opts, exe, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "gust: unknown tool %q (see gust --help)\n", args[0])
		return 2
	}
}

func run(cmd *exec.Cmd) int {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				return 128 + int(status.Signal())
			}
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 126
	}
	return 0
}

func cachePath() (string, error) {
	if dir := os.Getenv("GUST_CACHE_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "gust"), nil
}

func runZig(ctx context.Context, opts options, exe string, args []string) int {
	native := func() int { return run(exec.CommandContext(ctx, exe, args...)) }
	if len(args) == 0 || opts.bypass || (!zig.IsCompile(args) && args[0] != "build" && args[0] != "run") ||
		(args[0] == "build" && !zig.BuildSupported(args[1:])) || slices.Contains(args, "--listen=-") {
		return native()
	}
	b := &build{opts: opts}
	b.ctx, b.cancel = context.WithCancel(ctx)
	defer b.cancel()
	start := time.Now()
	defer func() {
		b.trace("summary   %d hits   %d local   %d pass-through   %s", b.hits.Load(), b.local.Load(), b.fallbacks.Load(), time.Since(start).Round(time.Millisecond))
	}()
	code, err := b.start(exe, args)
	if err == nil {
		return code
	}
	b.fallback(err)
	if ctx.Err() != nil {
		return 130
	}
	return native()
}

func (b *build) start(exe string, args []string) (int, error) {
	cache, err := cachePath()
	if err != nil {
		return 0, err
	}
	b.store, err = store.Open(cache)
	if err != nil {
		return 0, err
	}
	b.dir, err = os.Getwd()
	if err != nil {
		return 0, err
	}
	b.dir, err = filepath.EvalSymlinks(b.dir)
	if err != nil {
		return 0, err
	}
	b.tool, err = zig.Discover(b.ctx, exe, b.store.Dir)
	if err != nil {
		return 0, err
	}
	b.id, err = b.tool.Fingerprint(b.store.Dir)
	if err != nil {
		return 0, err
	}
	if args[0] == "build" {
		return b.runGraph(args[1:])
	}
	p, err := zig.PlanCompile(b.tool, b.id, b.dir, args, false)
	if err != nil {
		return 0, err
	}
	_, path, err := b.compile(p)
	if err != nil {
		return 0, err
	}
	if p.Run {
		return run(exec.CommandContext(b.ctx, path, p.RunArgs...)), nil
	}
	return 0, nil
}

func (b *build) trace(format string, args ...any) {
	if b.opts.trace {
		fmt.Fprintf(os.Stderr, "gust: "+format+"\n", args...)
	}
}

func (b *build) fallback(err error) {
	b.fallbacks.Add(1)
	b.trace("pass      %v", err)
}

func (b *build) compile(p zig.Plan) ([]byte, string, error) {
	start := time.Now()
	key := p.Key()
	if hit, ok := b.store.Lookup(key); ok {
		reply, path, err := b.restore(p, hit, true)
		if err == nil {
			b.hits.Add(1)
			b.trace("hit       %.12s   %s %s   %s", key, p.Args[0], p.Name, time.Since(start).Round(time.Millisecond))
			return reply, path, nil
		}
		b.trace("discard   %.12s   %v", key, err)
	}
	result, err := p.Compile(b.ctx, b.tool, b.dir, p.Cache, b.store)
	if err != nil {
		return nil, "", err
	}
	reply, path, err := b.restore(p, result, false)
	if err != nil {
		return nil, "", err
	}
	if err := b.store.Save(key, result); err != nil {
		b.trace("cache write failed: %v", err)
	}
	b.local.Add(1)
	b.trace("local     %.12s   %s %s   %s", key, p.Args[0], p.Name, time.Since(start).Round(time.Millisecond))
	return reply, path, nil
}

func (b *build) restore(p zig.Plan, result store.Result, cached bool) ([]byte, string, error) {
	report, err := zig.Parse(result.Reply, b.tool.Version)
	if err != nil {
		return nil, "", err
	}
	if err := store.Validate(result.Files); err != nil {
		return nil, "", err
	}
	dir := filepath.Join(p.Cache, "o", report.Digest)
	if cached {
		if err := b.store.Stage(result.Files, dir); err != nil {
			return nil, "", err
		}
		result.Reply = report.Cached(result.Reply)
	}
	if p.Listen {
		return result.Reply, "", nil
	}
	primary, err := p.Primary(result.Files)
	if err != nil {
		return nil, "", err
	}
	output := p.Output
	if output == "" && !p.Run && p.Args[0] != "test" {
		output = primary.Path
	}
	if output != "" {
		if st, err := os.Lstat(output); err == nil && !st.Mode().IsRegular() {
			return nil, "", errors.New("special output file")
		}
		if _, err := os.Stat(filepath.Dir(output)); err != nil {
			return nil, "", err
		}
		if err := b.store.Install(primary, output); err != nil {
			return nil, "", err
		}
	}
	return nil, filepath.Join(dir, primary.Path), nil
}
