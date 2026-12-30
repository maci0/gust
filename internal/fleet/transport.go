package fleet

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
)

type binary struct {
	id      string
	payload func() ([]byte, error)
}

func loadBinary() (binary, error) {
	path := os.Getenv("GUST_WORKER_BIN")
	if path == "" {
		var err error
		path, err = os.Executable()
		if err != nil {
			return binary{}, err
		}
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return binary{}, err
	}
	values := map[string]string{}
	for _, v := range info.Settings {
		values[v.Key] = v.Value
	}
	if info.Path != "gust/cmd/gust" || values["GOOS"] != "linux" || values["GOARCH"] != "amd64" || values["-trimpath"] != "true" {
		return binary{}, errors.New("set GUST_WORKER_BIN to the matching Linux amd64 Gust binary built with -trimpath")
	}
	file, err := store.Describe(path, "gust")
	if err != nil {
		return binary{}, err
	}
	// Most sessions already have this binary. Hash once to identify it,
	// then compress at most once, only if a remote cache actually misses.
	return binary{id: file.Hash, payload: sync.OnceValues(func() ([]byte, error) {
		return compressBinary(path, file)
	})}, nil
}

func compressBinary(path string, file store.File) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var compressed bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(gz, h), io.LimitReader(f, file.Size+1))
	if err != nil {
		return nil, err
	}
	if n != file.Size || hex.EncodeToString(h.Sum(nil)) != file.Hash {
		return nil, errors.New("worker executable changed during bootstrap")
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return compressed.Bytes(), nil
}

// This script is constant except for a lowercase SHA-256 and decimal sizes.
// It shares the same binary-safe stdin/stdout as the worker that replaces it.
// The client queues the ordinary Hello while the command starts. A cached
// executable reads it directly. On a miss discard exactly that frame and
// accept a fresh one after the verified executable upload.
func bootstrap(bin binary, helloSize int) string {
	return fmt.Sprintf(`set -eu
umask 077
base="$HOME/.cache/gust/worker"
mkdir -p "$base/bin"
bin="$base/bin/%[1]s"
check() { echo "%[1]s  $1" | sha256sum -c - >/dev/null 2>&1; }
if test -x "$bin" && check "$bin"; then
  echo GUST-HAVE
else
  head -c %[2]d >/dev/null
  echo GUST-SEND
  IFS= read -r size
  case "$size" in *[!0-9]*|"") exit 1 ;; esac
  tmp=$(mktemp "$base/bin/.upload.XXXXXXXX")
  trap "rm -f \"$tmp\"" EXIT
  head -c "$size" | gzip -d > "$tmp"
  check "$tmp"
  chmod 700 "$tmp"
  mv -f "$tmp" "$bin"
  trap - EXIT
fi
exec "$bin" __worker`, bin.id, helloSize)
}

// Exec constructs a command for one explicitly enrolled Sortie session.
func (c Config) Exec(ctx context.Context, name, script string) (*exec.Cmd, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if !namePattern.MatchString(name) || !slices.Contains(c.Workers, name) {
		return nil, errors.New("unsafe session name")
	}
	cli := c.Sortie
	if cli == "" {
		cli = "sortie"
	}
	if c.Via != "" {
		if strings.Contains(script, "'") {
			return nil, errors.New("unsafe worker bootstrap")
		}
		remote := cli + " exec " + name + " -- '" + script + "'"
		return exec.CommandContext(ctx, "ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=12", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2", "--", c.Via, remote), nil
	}
	if c.Sortie == "" {
		if _, err := exec.LookPath(cli); err != nil {
			if home, err := os.UserHomeDir(); err == nil {
				cli = filepath.Join(home, "go", "bin", "sortie")
			}
		}
	}
	return exec.CommandContext(ctx, cli, "exec", name, "--", script), nil
}

type transport struct {
	done   chan struct{}
	in     io.WriteCloser
	out    io.ReadCloser
	cancel context.CancelFunc
	conn   *worker.Conn
	mu     sync.Mutex
	stderr []byte
	once   sync.Once
}

func (t *transport) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stderr = append(t.stderr, p[:min(len(p), 4096-len(t.stderr))]...)
	return len(p), nil
}

func (t *transport) detail(err error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.stderr) > 0 {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(t.stderr)))
	}
	return err
}

func (t *transport) close() {
	t.once.Do(func() {
		t.in.Close()
		t.out.Close()
		// Give the normal EOF a chance to reach the remote worker.
		timer := time.AfterFunc(time.Second, t.cancel)
		<-t.done
		timer.Stop()
		t.cancel()
	})
}

func (c Config) connect(ctx context.Context, name string, bin binary, h worker.Hello) (*transport, error) {
	hello, err := h.Frame()
	if err != nil {
		return nil, err
	}
	child, cancel := context.WithCancel(ctx)
	cmd, err := c.Exec(child, name, bootstrap(bin, len(hello)))
	if err != nil {
		cancel()
		return nil, err
	}
	t := &transport{done: make(chan struct{}), cancel: cancel}
	cmd.Stderr = t
	cmd.WaitDelay = 2 * time.Second
	if t.in, err = cmd.StdinPipe(); err != nil {
		cancel()
		return nil, err
	}
	// Own the read end so Wait can run immediately without closing a
	// buffered worker reply. A helper that inherited the gateway's stdout
	// must not hold the handshake or a compiler read open after it exits.
	out, writer, err := os.Pipe()
	if err != nil {
		t.in.Close()
		cancel()
		return nil, err
	}
	t.out = out
	cmd.Stdout = writer
	if err := cmd.Start(); err != nil {
		t.in.Close()
		out.Close()
		writer.Close()
		cancel()
		return nil, err
	}
	writer.Close()
	go func() {
		_ = cmd.Wait()
		if err := out.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
			_ = out.Close()
		}
		close(t.done)
	}()
	timer := time.AfterFunc(4*time.Minute, cancel)
	defer timer.Stop()
	if err := t.handshake(bin, h, hello); err != nil {
		cancel()
		t.close()
		return nil, t.detail(err)
	}
	return t, nil
}

func (t *transport) handshake(bin binary, h worker.Hello, hello []byte) error {
	if _, err := t.in.Write(hello); err != nil {
		return err
	}
	reader := bufio.NewReader(t.out)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	t.conn = worker.NewConn(reader, t.in)
	switch string(line) {
	case "GUST-HAVE\n":
		return t.conn.AwaitReady(h)
	case "GUST-SEND\n":
		payload, err := bin.payload()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(t.in, len(payload)); err != nil {
			return err
		}
		if _, err := t.in.Write(payload); err != nil {
			return err
		}
		return t.conn.Start(h)
	default:
		return errors.New("unexpected response to worker bootstrap")
	}
}
