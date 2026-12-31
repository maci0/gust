package fleet

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gust/internal/relay"
	"gust/internal/store"
	"gust/internal/worker"
)

// gateway is a build's connection to the relay on the SSH host that runs
// Sortie. All worker streams share it, whatever the size of the fleet.
type gateway struct {
	mu     sync.Mutex
	t      *transport
	client *relay.Client
	opened int
	failed error
}

// errLogin means that SSH could not reach or enter the gateway. No worker
// behind it can be reached in another way.
var errLogin = errors.New("cannot log in to the gateway")

// relay returns the shared connection and opens it on first use. It returns
// nil if there is no gateway or no relay can run there, and every worker then
// gets its own connection. A lost connection is opened again once.
func (p *Pool) relay() (*relay.Client, error) {
	g := &p.gateway
	if p.rustLinks != nil {
		g = &p.rustLinks.gateway
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client != nil && g.client.Err() == nil {
		return g.client, nil
	}
	if errors.Is(g.failed, errLogin) {
		return nil, g.failed
	}
	if p.config.Via == "" || g.failed != nil || g.opened == 2 || p.spare.Err() != nil {
		return nil, nil
	}
	if g.t != nil {
		g.t.close()
		g.t, g.client = nil, nil
	}
	bin, err := p.binary()
	if err == nil {
		g.t, g.client, err = p.config.openRelay(p.spare, bin)
	}
	if err != nil {
		if p.spare.Err() != nil {
			return nil, nil
		}
		g.failed = err
		if errors.Is(err, errLogin) {
			return nil, err
		}
		p.Unavailable("the relay", err)
		return nil, nil
	}
	g.opened++
	return g.client, nil
}

// close hands the connection to the keeper if the relay holds idle workers.
func (g *gateway) close(c Config) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.t == nil {
		return
	}
	if c.Idle > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if names, err := g.client.Detach(ctx, c.Idle); err == nil && len(names) > 0 && g.t.hand(names, c.Via, c.Idle) {
			return
		}
	}
	g.t.close()
}

func (c Config) openRelay(ctx context.Context, bin binary) (*transport, *relay.Client, error) {
	return c.dial(ctx, bin, func(ctx context.Context) (*exec.Cmd, error) {
		// The gateway's login shell may not be a POSIX shell.
		script := bootstrap(bin, len(relay.Hello()), "__relay")
		return ssh(ctx, c.Via, "sh -c "+quote(script)), nil
	})
}

// machine is the connection to one worker process, which carries all jobs of
// a build on that machine.
type machine struct {
	mu          sync.Mutex
	t           *transport
	client      *relay.Client
	openError   error
	active      atomic.Int32
	connected   bool // guarded by rustWorker.mu
	unavailable bool // guarded by rustWorker.mu
}

const rustSortieConnections = 4

// RustLinks shares physical Sortie sessions across a Cargo build's toolchain
// pools. Each pool still schedules its own logical conversations.
type RustLinks struct {
	mu      sync.Mutex
	workers map[string]*rustWorker
	gateway gateway
	config  Config
}

type rustWorker struct {
	mu        sync.Mutex
	machines  []*machine
	first     chan struct{} // open until the first connection's handshake finishes
	lastError error
	closed    error
}

func (r *RustLinks) worker(name string) *rustWorker {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workers == nil {
		r.workers = make(map[string]*rustWorker)
	}
	w := r.workers[name]
	if w == nil {
		w = &rustWorker{}
		r.workers[name] = w
	}
	return w
}

func (w *rustWorker) take(ctx context.Context) (*machine, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w.mu.Lock()
		first := w.first
		if first == nil {
			m, err := w.reserve()
			w.mu.Unlock()
			return m, err
		}
		w.mu.Unlock()
		select {
		case <-first:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// reserve and rememberFailure run under the worker mutex.
func (w *rustWorker) reserve() (*machine, error) {
	if w.closed != nil {
		return nil, w.closed
	}
	// A link can disappear while all its streams are idle.
	for _, m := range w.machines {
		if m.connected {
			if err := m.connectionError(); err != nil {
				w.rememberFailure(err)
				break
			}
		}
	}
	if w.closed != nil {
		return nil, w.closed
	}
	var best *machine
	var load int32
	for _, m := range w.machines {
		if m.unavailable {
			continue
		}
		if n := m.active.Load(); best == nil || n < load {
			best, load = m, n
		}
	}
	if (best == nil || load > 0) && len(w.machines) < rustSortieConnections {
		best = &machine{}
		if len(w.machines) == 0 {
			w.first = make(chan struct{})
		}
		w.machines = append(w.machines, best)
	}
	if best == nil {
		return nil, w.lastError
	}
	best.active.Add(1)
	return best, nil
}

func (w *rustWorker) opened(m *machine, err error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.first != nil {
		close(w.first)
		w.first = nil
	}
	if w.closed != nil {
		return w.closed
	}
	if err == nil {
		m.connected = true
	} else {
		m.unavailable = true
		w.rememberFailure(err)
	}
	return err
}

func (w *rustWorker) lost(err error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed != nil {
		return w.closed
	}
	w.rememberFailure(err)
	return err
}

func (w *rustWorker) rememberFailure(err error) {
	w.lastError = err
	live := false
	for _, m := range w.machines {
		if m.connected {
			if m.connectionError() != nil {
				m.connected, m.unavailable = false, true
			} else {
				live = true
			}
		}
	}
	if !live {
		w.closed = err
	}
}

func (w *rustWorker) closedError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

// Close follows Close on every pool using these links.
// Close leaves healthy sessions open for the next build, whether it uses Cargo
// or Zig. The keeper holds one per machine, and a relay holds all of them.
func (r *RustLinks) Close() {
	var closing sync.WaitGroup
	for name, w := range r.workers {
		for _, m := range w.machines {
			closing.Go(func() { m.close(r.config, name) })
		}
	}
	closing.Wait()
	r.gateway.close(r.config)
}

func (m *machine) connectionError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil {
		if err := m.client.Err(); err != nil {
			return err
		}
		if m.t.done != nil {
			select {
			case <-m.t.done:
				return m.t.detail(io.EOF)
			default:
			}
		}
	}
	return nil
}

// open connects a machine on first use, through the relay if there is one.
func (p *Pool) open(ctx context.Context, name string, m *machine) (*relay.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil {
		return m.client, m.client.Err()
	}
	if m.openError != nil {
		return nil, m.openError
	}
	bin, err := p.binary()
	if err != nil {
		return nil, err
	}
	r, err := p.relay()
	switch {
	case err != nil:
	case r != nil:
		m.t, m.client, err = p.config.through(ctx, r, name, bin)
	default:
		m.t, m.client, err = p.config.dial(ctx, bin, func(ctx context.Context) (*exec.Cmd, error) {
			return p.config.Exec(ctx, name, bootstrap(bin, len(relay.Hello()), "__worker"))
		})
	}
	if p.rustLinks != nil {
		m.openError = err
	}
	return m.client, err
}

// close leaves a healthy machine open for the next build.
func (m *machine) close(c Config, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil {
		return
	}
	if c.Idle > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := m.client.Detach(ctx, c.Idle); err == nil {
			if m.t.stream != nil && m.t.stream.Keep() == nil {
				return
			}
			if m.t.stream == nil && m.t.hand([]string{name}, c.Via, c.Idle) {
				return
			}
		}
	}
	m.t.close()
}

// converse starts a job slot on a connected machine. The worker checks its
// toolchain for every conversation.
func converse(ctx context.Context, m *relay.Client, name string, h worker.Hello) (*transport, error) {
	s, _, err := m.Open(ctx, relay.Request{Name: name, Fresh: true})
	if err != nil {
		return nil, err
	}
	t := &transport{in: s, out: s, stream: s, cancel: func() { s.Close() }, conn: worker.NewConn(s, s)}
	if err := t.within(ctx, openTimeout, func() error { return t.conn.Start(h) }); err != nil {
		t.close()
		return nil, err
	}
	return t, nil
}

// through reaches a machine by a stream on the gateway's relay. The relay may
// still run its worker from an earlier build.
func (c Config) through(ctx context.Context, r *relay.Client, name string, bin binary) (*transport, *relay.Client, error) {
	args, err := c.arguments(name, bootstrap(bin, len(relay.Hello()), "__worker"))
	if err != nil {
		return nil, nil, err
	}
	request := relay.Request{
		Name: name, Args: args, Key: store.Sum([]byte(strings.Join(args, "\x00"))),
		Fresh: c.Idle <= 0, Idle: int64(c.Idle / time.Second),
	}
	for {
		s, reused, err := r.Open(ctx, request)
		if err != nil {
			return nil, nil, err
		}
		t := &transport{in: s, out: s, stream: s, cancel: func() { s.Close() }}
		client, err := t.greet(ctx, bin, reused)
		if err == nil {
			return t, client, nil
		}
		t.close()
		if !reused || ctx.Err() != nil {
			return nil, nil, err
		}
		request.Fresh = true
	}
}

// dial starts a session process, or takes over the one that the keeper holds
// for exactly this command.
func (c Config) dial(ctx context.Context, bin binary, command func(context.Context) (*exec.Cmd, error)) (*transport, *relay.Client, error) {
	cmd, err := command(ctx)
	if err != nil {
		return nil, nil, err
	}
	key := linkKey(cmd)
	if c.Idle > 0 {
		if t := lease(key); t != nil {
			if client, err := t.greet(ctx, bin, true); err == nil {
				return t, client, nil
			}
			t.close()
		}
	}
	var client *relay.Client
	t, err := c.login(ctx, func() (*transport, error) {
		// A kept session outlives this build, so cancellation applies while
		// connecting and compiling, not to the process itself.
		child, cancel := context.WithCancel(context.WithoutCancel(ctx))
		cmd, err := command(child)
		if err != nil {
			cancel()
			return nil, err
		}
		t, err := launch(cmd, cancel, c.Idle > 0)
		if err != nil {
			return nil, err
		}
		t.key = key
		if client, err = t.greet(ctx, bin, false); err == nil {
			return t, nil
		}
		select {
		case <-t.done: // Read the exit status before cancel changes it.
		case <-time.After(500 * time.Millisecond):
		}
		t.cancel()
		t.close()
		if c.Via != "" && t.code == 255 { // OpenSSH's own errors
			err = errLogin
		}
		return nil, t.detail(err)
	})
	return t, client, err
}

// greet starts to use a connection. A new one has to install and start Gust
// first. A kept one already runs it.
func (t *transport) greet(ctx context.Context, bin binary, running bool) (client *relay.Client, err error) {
	hello, limit := relay.Hello(), openTimeout
	if running {
		limit = renewTimeout
	}
	err = t.within(ctx, limit, func() error {
		in, sent := bufio.NewReader(t.out), false
		if !running {
			if in, sent, err = t.prepare(bin, hello); err != nil {
				return err
			}
		}
		if !sent {
			if _, err := t.in.Write(hello); err != nil {
				return err
			}
		}
		client, err = relay.Connect(in, t.in)
		return err
	})
	return client, err
}

// Relay serves one client on a gateway. The client chose the command from the
// user's configuration, and could run it there over SSH just as well.
func Relay(ctx context.Context, in io.Reader, out io.Writer) error {
	return relay.Serve(ctx, in, out, func(r relay.Request) (*relay.Command, error) {
		cmd, err := command(ctx, r.Args)
		if err != nil {
			return nil, err
		}
		return relay.Process(cmd)
	})
}

// prepare starts the program on the other side. A cached one has received the
// hello already. Otherwise the shell discarded it to receive the program.
func (t *transport) prepare(bin binary, hello []byte) (in *bufio.Reader, sent bool, err error) {
	if _, err := t.in.Write(hello); err != nil {
		return nil, false, err
	}
	in = bufio.NewReader(t.out)
	line, err := in.ReadSlice('\n')
	if err != nil {
		return nil, false, err
	}
	trimmed := strings.TrimSuffix(string(line), "\n")
	if trimmed == "GUST-HAVE" {
		cacheBootstrapBinary(bin.cacheDir, bin)
		return in, true, nil
	}
	if trimmed == "GUST-SEND" || strings.HasPrefix(trimmed, "GUST-SEND ") {
		oldID := strings.TrimSpace(strings.TrimPrefix(trimmed, "GUST-SEND"))
		if oldID != "" {
			if patch, ok := deltaBinary(bin.cacheDir, oldID, bin); ok {
				if payload, err := bin.payload(); err != nil || len(patch) < len(payload) {
					if _, err := fmt.Fprintf(t.in, "P %d\n", len(patch)); err != nil {
						return nil, false, err
					}
					_, err = t.in.Write(patch)
					if err == nil {
						cacheBootstrapBinary(bin.cacheDir, bin)
					}
					return in, false, err
				}
			}
		}
		payload, err := bin.payload()
		if err != nil {
			return nil, false, err
		}
		if _, err := fmt.Fprintf(t.in, "G %d\n", len(payload)); err != nil {
			return nil, false, err
		}
		_, err = t.in.Write(payload)
		if err == nil {
			cacheBootstrapBinary(bin.cacheDir, bin)
		}
		return in, false, err
	}
	return nil, false, errors.New("unexpected response to worker bootstrap")
}
