// Command projectcheck compares a generated Zig graph with plain Zig.
// It never provisions workers. Live checks require an enrolled Sortie fleet.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"gust/scripts/internal/zigcheck"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/projectcheck [options]

OPTIONS
  --size N       Number of programs importing the shared module (default 8)
  --seed N       Deterministic source seed (default 1)
  --jobs N       Zig build concurrency (default 4)
  --zig PATH     Compiler (default GUST_ZIG or zig)
  --gust PATH    Gust executable (default bin/gust)
  --local        Check plain Zig and local Gust only
  --live         Replace simulated workers with enrolled Sortie workers
  --workers CSV  Select up to four workers
  --keep         Keep the temporary directory for inspection
  --timeout T    Bound the complete check (default 20m)

EXAMPLES
  scripts/headless.sh go run ./scripts/projectcheck --size 64 --jobs 16
  scripts/headless.sh go run ./scripts/projectcheck --zig zig16 --jobs 1
  scripts/headless.sh go run ./scripts/projectcheck --live
`

type options struct {
	size, jobs         int
	seed               uint64
	zig, gust, workers string
	local, live, keep  bool
	timeout            time.Duration
}

func parse(args []string, out io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet("projectcheck", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() { fmt.Fprint(out, usage) }
	fs.IntVar(&o.size, "size", 8, "")
	fs.IntVar(&o.jobs, "jobs", 4, "")
	fs.Uint64Var(&o.seed, "seed", 1, "")
	fs.StringVar(&o.zig, "zig", cmp.Or(os.Getenv("GUST_ZIG"), "zig"), "")
	fs.StringVar(&o.gust, "gust", "bin/gust", "")
	fs.StringVar(&o.workers, "workers", "", "")
	fs.BoolVar(&o.live, "live", false, "")
	fs.BoolVar(&o.local, "local", false, "")
	fs.BoolVar(&o.keep, "keep", false, "")
	fs.DurationVar(&o.timeout, "timeout", 20*time.Minute, "")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() != 0 || o.size < 1 || o.size > 1024 || o.jobs < 1 || o.timeout <= 0 {
		return o, errors.New("expected size 1..1024, positive jobs and timeout, and no positional arguments")
	}
	if o.local && (o.live || o.workers != "") {
		return o, errors.New("--local excludes --live and --workers")
	}
	if o.live && os.Getenv("GUST_WORKERS") != "" {
		return o, errors.New("unset GUST_WORKERS and use --workers to select enrolled sessions")
	}
	return o, nil
}

type suite struct {
	options
	root, dir, version, opt, route string
	env, names                     []string
	out                            io.Writer
	reference                      map[string]result
	keys                           map[string]string
	used                           map[string][]string
	workerHits                     map[string]int
}

func (s *suite) command(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, cmd.Env = s.dir, s.env
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

func absolute(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

func run(parent context.Context, args []string, out io.Writer) error {
	o, err := parse(args, out)
	if err != nil {
		return err
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("projectcheck requires Linux x86-64")
	}
	ctx, cancel := context.WithTimeout(parent, o.timeout)
	defer cancel()
	s := suite{options: o, out: out, reference: map[string]result{}, used: map[string][]string{}, workerHits: map[string]int{}}
	if s.gust, err = absolute(o.gust); err != nil {
		return fmt.Errorf("make build or select --gust: %w", err)
	}
	if s.zig, err = absolute(o.zig); err != nil {
		return err
	}
	cfg, err := zigcheck.Configuration(o.live, o.workers)
	if err != nil {
		return err
	}
	if o.live && cfg.Provider != "" && cfg.Provider != "sortie" {
		return errors.New("--live requires enrolled Sortie sessions")
	}
	s.names = cfg.Workers
	root, err := os.MkdirTemp("", "gust-project-")
	if err != nil {
		return err
	}
	if o.keep {
		fmt.Fprintln(out, "Keeping", root)
	} else {
		defer os.RemoveAll(root)
	}
	if s.root, err = filepath.Abs(root); err != nil {
		return err
	}
	if err := zigcheck.Setup(s.root, s.zig); err != nil {
		return err
	}
	s.dir = filepath.Join(s.root, "project")
	if s.env, err = zigcheck.Environment(s.root, s.zig, "", "local", cfg, false, false); err != nil {
		return err
	}
	version, err := s.command(ctx, s.zig, "version").Output()
	if err != nil {
		return err
	}
	s.version = strings.TrimSpace(string(version))
	switch s.version {
	case "0.17.1":
		s.opt = "small"
	case "0.16.0":
		s.opt = "ReleaseSmall"
	default:
		return fmt.Errorf("unsupported Zig %s, use 0.17.1 or 0.16.0", s.version)
	}
	fmt.Fprintf(out, "Zig %s   size %d   seed %d   -j%d\n", s.version, s.size, s.seed, s.jobs)
	routes := []string{"plain", "local"}
	if !o.local {
		routes = append(routes, "worker")
	}
	for _, s.route = range routes {
		if s.route == "worker" {
			s.dir = filepath.Join(s.root, "worker project")
			if s.env, err = zigcheck.Environment(s.root, s.zig, "", "worker", cfg, s.live, false); err != nil {
				return err
			}
			fmt.Fprintf(out, "\nWorkers  %s   live=%t\n", strings.Join(s.names, ", "), s.live)
		}
		if err := s.check(ctx); err != nil {
			return fmt.Errorf("%s: %w", s.route, err)
		}
	}
	fmt.Fprintln(out, "\nPASS  Outputs, tests, diagnostics, routes and cache invalidation verified")
	return nil
}

func (s *suite) check(ctx context.Context) error {
	s.keys = map[string]string{}
	if err := os.RemoveAll(s.dir); err != nil {
		return err
	}
	pkg, err := generate(ctx, s.dir, s.zig, s.env, s.size, s.seed)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.out, "\n%-16s %4s %5s %6s %4s %8s %8s %8s %8s %8s\n", strings.ToUpper(s.route), "HIT", "LOCAL", "REMOTE", "PASS", "WALL ms", "CPU ms", "RSS KiB", "READ KiB", "WR KiB")
	for _, p := range phases(s.size, s.seed, pkg) {
		if err := s.phase(ctx, p); err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		}
	}
	if err := s.cross(ctx); err != nil {
		return err
	}
	if s.route == "worker" {
		fmt.Fprintln(s.out, "\nWORKER            BUILT   CACHED   ACTIONS (* worker cache hit)")
		for _, name := range s.names {
			actions := s.used[name]
			fmt.Fprintf(s.out, "%-16s %6d %8d", name, len(actions)-s.workerHits[name], s.workerHits[name])
			for i, action := range actions {
				if i > 0 && i%3 == 0 {
					fmt.Fprintf(s.out, "\n%32s", "")
				}
				fmt.Fprintf(s.out, "   %-19s", action)
			}
			fmt.Fprintln(s.out)
			// part0 must wait for the generator. Only the other programs,
			// generator and two libraries are initially independent.
			if len(actions) == 0 && min(s.jobs, s.size+2) >= len(s.names) {
				return fmt.Errorf("worker %s never used", name)
			}
		}
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "projectcheck:", err)
		fmt.Fprint(os.Stderr, "Reproduce with scripts/headless.sh go run ./scripts/projectcheck")
		for _, arg := range os.Args[1:] {
			fmt.Fprintf(os.Stderr, " '%s'", strings.ReplaceAll(arg, "'", "'\\''"))
		}
		fmt.Fprintln(os.Stderr)
		os.Exit(1)
	}
}
