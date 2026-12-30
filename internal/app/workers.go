package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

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

const workersHelp = `USAGE
  gust [--via=HOST] workers [list | set NAME... | check | disconnect | clear] [--json]

COMMANDS
  list        Show enrolled sessions without connecting
  set         Replace the selection with these gust- sessions
  check       Connect and compare each worker's compiler with yours
  disconnect  Close sessions kept open between builds
  clear       Forget the selection and disconnect. The machines keep running

EXAMPLES
  gust workers set gust-1 gust-2             Use two local Sortie sessions
  gust --via=buildhost workers set gust-1    Reach Sortie over SSH
  gust workers check                         Verify before building
`

func workers(ctx context.Context, opts options, args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Print(workersHelp)
		return 0
	}
	action := "list"
	if len(args) > 0 {
		action = args[0]
		args = args[1:]
	}
	asJSON := slices.Contains(args, "--json")
	args = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == "--json" })
	if action == "--json" {
		action, asJSON = "list", true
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
	if action == "disconnect" {
		return disconnect(true)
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
		if action == "clear" {
			disconnect(false)
		}
	case "check":
		if len(config.Workers) == 0 {
			fmt.Fprintln(os.Stderr, "gust: no workers configured")
			return 1
		}
		return check(ctx, config, asJSON)
	default:
		fmt.Fprintln(os.Stderr, "gust: expected workers list, set, check, disconnect or clear")
		return 2
	}
	return show(config, asJSON)
}

type workerStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // open, in use or closed for list, ready or failed for check
	Detail string `json:"detail,omitempty"`
}

type workerReport struct {
	Via     string         `json:"via,omitempty"`
	Zig     string         `json:"zig,omitempty"`
	ToolID  string         `json:"toolchain,omitempty"`
	Workers []workerStatus `json:"workers"`
}

func (r workerReport) print(asJSON bool, last string) int {
	code := 0
	for _, w := range r.Workers {
		if w.Status == "failed" {
			code = 1
		}
	}
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
			return 1
		}
		return code
	}
	fmt.Printf("%-24s  %-8s  %s\n", "WORKER", "STATUS", last)
	for _, w := range r.Workers {
		fmt.Printf("%-24s  %-8s  %s\n", w.Name, w.Status, w.Detail)
	}
	return code
}

// show never opens a session. It only asks the local keeper about its own.
func show(c fleet.Config, asJSON bool) int {
	if len(c.Workers) == 0 && !asJSON {
		fmt.Println("No workers configured. Compiling locally.")
		return 0
	}
	links := fleet.Links()
	r := workerReport{Via: c.Via, Workers: []workerStatus{}}
	for _, name := range c.Workers {
		w := workerStatus{Name: name, Status: "closed", Detail: "local"}
		if c.Via != "" {
			w.Detail = c.Via
		}
		for _, l := range links {
			if l.Worker == name && l.Via == c.Via && w.Status != "in use" {
				w.Status = "open"
				if l.InUse {
					w.Status = "in use"
				}
			}
		}
		r.Workers = append(r.Workers, w)
	}
	return r.print(asJSON, "SORTIE HOST")
}

func disconnect(verbose bool) int {
	n, err := fleet.Disconnect()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 1
	}
	if verbose {
		noun := "sessions"
		if n == 1 {
			noun = "session"
		}
		fmt.Printf("Closed %d kept %s.\n", n, noun)
	}
	return 0
}

func check(ctx context.Context, c fleet.Config, asJSON bool) int {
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
	r := workerReport{Via: c.Via, Zig: t.Version, ToolID: id, Workers: []workerStatus{}}
	for i, err := range pool.Check() {
		w := workerStatus{c.Workers[i], "ready", fmt.Sprintf("Zig %s  %.12s", t.Version, id)}
		if err != nil {
			w.Status, w.Detail = "failed", err.Error()
		}
		r.Workers = append(r.Workers, w)
	}
	return r.print(asJSON, "COMPILER")
}
