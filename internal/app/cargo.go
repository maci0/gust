package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"gust/internal/fleet"
	"gust/internal/rustcompile"
	"gust/internal/store"
	"gust/internal/traditional"
)

const rustSocket = "GUST_INTERNAL_RUST_SOCKET"
const rustLauncher = "gust-cargo-rustc"

type rustRequest struct {
	Dir, Compiler string
	Args, Env     []string
}

func IsRustShim() bool {
	return filepath.Base(os.Args[0]) == rustLauncher
}

func RustShim(args []string) int {
	if len(args) == 0 {
		return 2
	}
	exe, err := exec.LookPath(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, rustSocket+"=")
	})
	if addr := os.Getenv(rustSocket); addr != "" {
		dir, err := os.Getwd()
		if err == nil {
			if answer := requestRust(addr, rustRequest{Dir: dir, Compiler: exe, Args: args[1:], Env: env}); answer != nil {
				_, outErr := os.Stdout.Write(answer.Stdout)
				_, errErr := os.Stderr.Write(answer.Stderr)
				if outErr != nil || errErr != nil {
					return 1
				}
				return 0
			}
		}
	}
	if err := syscall.Exec(exe, args, env); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return 126
}

func requestRust(addr string, req rustRequest) *rustcompile.Reply {
	conn, err := net.DialTimeout("unix", addr, 2*time.Second)
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil
	}
	var reply *rustcompile.Reply
	if err := json.NewDecoder(io.LimitReader(conn, store.MaxRecord)).Decode(&reply); err != nil {
		return nil
	}
	return reply
}

type rustBuild struct {
	context.Context
	cfg   fleet.Config
	store *store.Store
	opts  options
	tools sync.Map
}

type rustPool struct {
	tool rustcompile.Tool
	pool *fleet.Pool
}

func runCargo(ctx context.Context, opts options, args []string) int {
	o := traditional.Options{Trace: opts.trace, Local: opts.local, NoCache: opts.bypass}
	native := func() int { return traditional.Run(ctx, "cargo", args, o) }
	if opts.local || opts.bypass {
		return native()
	}
	cfg, err := fleet.Load(opts.names, opts.via)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return 2
	}
	if len(cfg.Workers) == 0 {
		return native()
	}
	cache, err := store.UserDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return native()
	}
	s, err := store.Open(cache)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return native()
	}
	dir, err := os.MkdirTemp("", "gust-rust-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return native()
	}
	defer os.RemoveAll(dir)
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		return native()
	}
	o.CargoWrapper = filepath.Join(dir, rustLauncher)
	if err := os.Symlink(exe, o.CargoWrapper); err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		o.CargoWrapper = ""
		return native()
	}
	o.CargoSocket = filepath.Join(dir, "s")
	ln, err := net.Listen("unix", o.CargoSocket)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gust:", err)
		o.CargoWrapper = ""
		return native()
	}
	buildCtx, cancel := context.WithCancel(ctx)
	b := rustBuild{Context: buildCtx, cfg: cfg, store: s, opts: opts}
	done := make(chan struct{})
	var handlers sync.WaitGroup
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			handlers.Go(func() { b.handle(c) })
		}
	}()
	code := native()
	_ = ln.Close()
	<-done
	cancel()
	handlers.Wait()
	b.tools.Range(func(_, value any) bool {
		if p, err := value.(func() (*rustPool, error))(); err == nil {
			p.pool.Close()
		}
		return true
	})
	return code
}

func (b *rustBuild) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req rustRequest
	if err := json.NewDecoder(io.LimitReader(conn, store.MaxRecord)).Decode(&req); err != nil {
		return
	}
	reply := b.compile(req)
	_ = json.NewEncoder(conn).Encode(reply)
}

func (b *rustBuild) report(e event) {
	e.Command = "rustc"
	(&build{opts: b.opts}).report(e)
}

func (b *rustBuild) compile(req rustRequest) *rustcompile.Reply {
	start := time.Now()
	p, err := rustcompile.Parse(req.Args)
	if err != nil {
		if err.Error() != "compiler query" {
			b.report(event{Event: "local", Name: p.Name, Reason: err.Error()})
		}
		return nil
	}
	local := func(err error) *rustcompile.Reply {
		b.report(event{Event: "local", Name: p.Name, Reason: err.Error()})
		return nil
	}
	value, _ := b.tools.LoadOrStore(req.Compiler, sync.OnceValues(func() (*rustPool, error) {
		tool, err := rustcompile.Inspect(b.Context, req.Compiler)
		if err != nil {
			return nil, err
		}
		return &rustPool{tool: tool, pool: fleet.NewRust(b.Context, b.cfg, b.store, tool)}, nil
	}))
	tools, err := value.(func() (*rustPool, error))()
	if err != nil {
		return local(err)
	}
	a, err := rustcompile.Plan(b.Context, tools.tool, req.Dir, p, req.Env)
	if err != nil {
		return local(err)
	}
	key := a.Key()
	restore := func(result store.Result) (rustcompile.Reply, error) {
		reply, err := a.CheckResult(result)
		if err != nil {
			return reply, err
		}
		if err := a.VerifyInputs(); err != nil {
			return reply, err
		}
		return reply, b.store.Stage(result.Files, p.OutDir)
	}
	if result, ok := b.store.Lookup(key); ok {
		if reply, err := restore(result); err == nil {
			b.report(event{Event: "hit", Key: key, Name: p.Name, Cached: true, Duration: time.Since(start).Milliseconds()})
			return &reply
		}
	}
	out, host, err := tools.pool.CompileRust(a)
	if err != nil {
		return local(fmt.Errorf("worker %s: %w", host, err))
	}
	reply, err := restore(out.Result)
	if err != nil {
		return local(err)
	}
	if err := b.store.Save(key, out.Result); err != nil {
		b.report(event{Event: "cache", Reason: "could not record Rust result"})
	}
	b.report(event{Event: "remote", Name: p.Name, Key: key, Worker: host, Cached: out.Cached,
		Sent: out.Sent, Received: out.Received, Duration: time.Since(start).Milliseconds()})
	return &reply
}
