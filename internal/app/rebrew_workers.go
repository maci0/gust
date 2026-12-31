package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gust/internal/fleet"
	"gust/internal/rebrewcompile"
)

const rebrewSocketEnv = "GUST_REBREW_SOCKET"
const rebrewWorkerCommand = `PATH="$HOME/.local/bin:$PATH" exec rebrew-gust-worker`

type rebrewWorkers struct {
	config fleet.Config
	ready  chan string
	opts   options
	active atomic.Int64
}

func runRebrewWorkers(ctx context.Context, opts options, executable string, args []string) (int, bool) {
	if os.Getenv(rebrewSocketEnv) != "" {
		// A nested call already has an owning coordinator.
		return 0, false
	}
	mode := os.Getenv("GUST_REBREW")
	if mode != "" && mode != "sortie" {
		return 0, false
	}
	config, err := fleet.Load(opts.names, opts.via)
	if err != nil {
		if mode == "" {
			return 0, false
		}
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2, true
	}
	if (mode == "" && !config.Rebrew) || len(config.Workers) == 0 || config.Route == "local" {
		return 0, false
	}
	if config.WorkerSlots > 1024 {
		fmt.Fprintln(os.Stderr, "gust: Rebrew needs at most 1024 slots per worker")
		return 2, true
	}
	tmp := os.TempDir()
	if len(tmp) > 65 {
		// A deep project temp directory can exceed the Unix socket path limit.
		tmp = "/tmp"
	}
	dir, err := os.MkdirTemp(tmp, "gust-rebrew-")
	if err != nil {
		return 0, false
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "compiler.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return 0, false
	}
	if err := os.Chmod(socket, 0600); err != nil {
		listener.Close()
		return 0, false
	}
	slots := max(1, config.WorkerSlots)
	workers := rebrewWorkers{config: config, ready: make(chan string, len(config.Workers)*slots), opts: opts}
	for range slots {
		for _, name := range config.Workers {
			workers.ready <- name
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var handlers sync.WaitGroup
		defer handlers.Wait()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			handlers.Go(func() { workers.serve(ctx, conn) })
		}
	}()
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, rebrewSocketEnv+"=")
	}), rebrewSocketEnv+"="+socket)
	code := run(cmd)
	cancel()
	listener.Close()
	<-done
	return code, true
}

func (w *rebrewWorkers) serve(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var action rebrewcompile.Action
	result := rebrewcompile.Result{Decision: "local"}
	if rebrewcompile.ReadMessage(conn, &action) == nil && action.Validate() == nil {
		result = w.compile(ctx, action)
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = json.NewEncoder(conn).Encode(result)
}

func (w *rebrewWorkers) compile(ctx context.Context, action rebrewcompile.Action) rebrewcompile.Result {
	local := rebrewcompile.Result{Decision: "local"}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(action.TimeoutMS)*time.Millisecond)
	defer cancel()
	var name string
	select {
	case <-ctx.Done():
		return local
	case name = <-w.ready:
		defer func() { w.ready <- name }()
	}
	cmd, err := w.config.Exec(ctx, name, rebrewWorkerCommand)
	if err != nil {
		w.trace("rebrew_fallback", name)
		return local
	}
	var request bytes.Buffer
	if err := json.NewEncoder(&request).Encode(action); err != nil || request.Len() > rebrewcompile.MaxMessage {
		return local
	}
	cmd.Stdin = &request
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		w.trace("rebrew_fallback", name)
		return local
	}
	active := w.active.Add(1)
	defer w.active.Add(-1)
	if w.opts.json {
		_ = json.NewEncoder(os.Stderr).Encode(map[string]any{"event": "rebrew_start", "worker": name, "inflight": active})
	}
	var result rebrewcompile.Result
	readErr := rebrewcompile.ReadMessage(stdout, &result)
	if readErr != nil {
		cancel()
	}
	if err := cmd.Wait(); err != nil || readErr != nil || result.Validate(action) != nil {
		w.trace("rebrew_fallback", name)
		return local
	}
	w.trace("rebrew_remote", name)
	return result
}

func (w *rebrewWorkers) trace(event, name string) {
	if w.opts.json {
		_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"event": event, "worker": name})
	} else if w.opts.trace {
		fmt.Fprintf(os.Stderr, "gust: %s: %s\n", event, name)
	}
}
