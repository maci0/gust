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
		if names, err := g.client.Detach(ctx); err == nil && len(names) > 0 && g.t.hand(names, c.Via, c.Idle) {
			return
		}
	}
	g.t.close()
}

func ssh(ctx context.Context, via, remote string) *exec.Cmd {
	return exec.CommandContext(ctx, "ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=12", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2", "--", via, remote)
}

func (c Config) openRelay(ctx context.Context, bin binary) (*transport, *relay.Client, error) {
	hello := relay.Hello()
	// The gateway's login shell may not be a POSIX shell.
	script := bootstrap(bin, len(hello), "__relay")
	if strings.Contains(script, "'") {
		return nil, nil, errors.New("unsafe relay bootstrap")
	}
	remote := "sh -c '" + script + "'"
	key := linkKey(ssh(ctx, c.Via, remote), hello)
	var client *relay.Client
	if c.Idle > 0 {
		if t := lease(key); t != nil {
			err := t.within(ctx, renewTimeout, func() (err error) {
				if _, err = t.in.Write(hello); err == nil {
					client, err = relay.Connect(t.out, t.in)
				}
				return err
			})
			if err == nil {
				return t, client, nil
			}
			t.close()
		}
	}
	t, err := c.login(ctx, func() (*transport, error) {
		child, cancel := context.WithCancel(context.WithoutCancel(ctx))
		t, err := launch(ssh(child, c.Via, remote), cancel, c.Idle > 0)
		if err != nil {
			return nil, err
		}
		t.key = key
		err = t.within(ctx, openTimeout, func() error {
			in, sent, err := t.prepare(bin, hello)
			if err == nil && !sent {
				_, err = t.in.Write(hello)
			}
			if err == nil {
				client, err = relay.Connect(in, t.in)
			}
			return err
		})
		if err != nil {
			select {
			case <-t.done: // Read the exit status before cancel changes it.
			case <-time.After(500 * time.Millisecond):
			}
			t.cancel()
			t.close()
			if t.code == 255 { // OpenSSH's own errors
				err = errLogin
			}
			return nil, t.detail(err)
		}
		return t, nil
	})
	return t, client, err
}

// through opens a worker stream on the relay. A worker that an earlier build
// left idle has to confirm its toolchain, and is replaced if it does not.
func (c Config) through(ctx context.Context, r *relay.Client, name string, bin binary, h worker.Hello) (*transport, error) {
	hello, err := h.Frame()
	if err != nil {
		return nil, err
	}
	request := relay.Request{
		Name: name, Program: c.Sortie, Script: bootstrap(bin, len(hello), "__worker"),
		Fresh: c.Idle <= 0, Idle: int64(c.Idle / time.Second),
	}
	request.Key = store.Sum([]byte(strings.Join([]string{name, c.Sortie, request.Script, string(hello)}, "\x00")))
	for {
		s, reused, err := r.Open(ctx, request)
		if err != nil {
			return nil, err
		}
		t := &transport{key: request.Key, in: s, out: s, stream: s, cancel: func() { s.Close() }}
		if reused {
			t.conn = worker.NewConn(s, s)
			err = t.within(ctx, renewTimeout, func() error { return t.conn.Renew(h) })
		} else {
			err = t.within(ctx, openTimeout, func() error { return t.handshake(bin, h, hello) })
		}
		if err == nil {
			return t, nil
		}
		t.close()
		if !reused || ctx.Err() != nil {
			return nil, err
		}
		request.Fresh = true
	}
}

// Relay serves one client on a gateway. It runs Sortie only for names that
// Gust may use, although its client could run anything there over SSH.
func Relay(ctx context.Context, in io.Reader, out io.Writer) error {
	return relay.Serve(in, out, func(r relay.Request) (*exec.Cmd, error) {
		return Config{Workers: []string{r.Name}, Sortie: r.Program}.Exec(ctx, r.Name, r.Script)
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
	switch string(line) {
	case "GUST-HAVE\n":
		return in, true, nil
	case "GUST-SEND\n":
		payload, err := bin.payload()
		if err != nil {
			return nil, false, err
		}
		if _, err := fmt.Fprintln(t.in, len(payload)); err != nil {
			return nil, false, err
		}
		_, err = t.in.Write(payload)
		return in, false, err
	}
	return nil, false, errors.New("unexpected response to worker bootstrap")
}
