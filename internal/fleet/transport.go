package fleet

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"gust/internal/relay"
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
func bootstrap(bin binary, helloSize int, mode string) string {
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
exec "$bin" %[3]s`, bin.id, helloSize, mode)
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
		return ssh(ctx, c.Via, remote), nil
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
	key    string
	in     io.WriteCloser
	out    io.ReadCloser
	files  []*os.File    // in, out and the unlinked stderr of a process
	stream *relay.Stream // set instead of files on a relay
	cancel func()
	conn   *worker.Conn
	once   sync.Once
	done   chan struct{} // closed when a process started here exits
	code   int           // its exit status, valid once done is closed
	lease  *net.UnixConn // set when a keeper owns the session
}

func (t *transport) detail(err error) error {
	if t.files == nil {
		return err // The relay adds the last words itself.
	}
	log := t.files[2]
	st, statErr := log.Stat()
	if statErr != nil {
		return err
	}
	buf := make([]byte, 4096)
	n, _ := log.ReadAt(buf, max(0, st.Size()-int64(len(buf))))
	if text := strings.TrimSpace(string(buf[:n])); text != "" {
		return fmt.Errorf("%w (%s)", err, text)
	}
	return err
}

func (t *transport) close() {
	t.once.Do(func() {
		t.in.Close()
		t.out.Close()
		if t.done != nil {
			// Give the normal EOF a chance to reach the remote worker.
			timer := time.AfterFunc(time.Second, t.cancel)
			<-t.done
			timer.Stop()
		}
		t.cancel()
	})
}

// login repeats an attempt that an SSH server refused. Under many simultaneous
// logins, servers refuse some at random, by default from the tenth on. The
// pauses grow and are random, so any number of workers can connect at once.
// Every other error is final.
func (c Config) login(ctx context.Context, attempt func() (*transport, error)) (*transport, error) {
	for pause := 100 * time.Millisecond; ; pause *= 2 {
		t, err := attempt()
		if err == nil || c.Via == "" || !loginRefused(err) || pause > 5*time.Second {
			return t, err
		}
		select {
		case <-time.After(pause/2 + rand.N(pause)):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// The client reports a refusal only in words, and exits with the same status
// for every error.
func loginRefused(err error) bool {
	text := err.Error()
	return strings.Contains(text, "kex_exchange_identification") || strings.Contains(text, "Exceeded MaxStartups")
}

// connect opens a session of its own for one stream.
func (c Config) connect(ctx context.Context, name string, bin binary, h worker.Hello) (*transport, error) {
	return c.login(ctx, func() (*transport, error) { return c.open(ctx, name, bin, h) })
}

func (c Config) open(ctx context.Context, name string, bin binary, h worker.Hello) (*transport, error) {
	hello, err := h.Frame()
	if err != nil {
		return nil, err
	}
	// A kept session outlives this build, so cancellation applies while
	// connecting and compiling, not to the process itself.
	child, cancel := context.WithCancel(context.WithoutCancel(ctx))
	cmd, err := c.Exec(child, name, bootstrap(bin, len(hello), "__worker"))
	if err != nil {
		cancel()
		return nil, err
	}
	key := linkKey(cmd, hello)
	if c.Idle > 0 {
		if kept := borrow(ctx, key, h); kept != nil {
			cancel()
			return kept, nil
		}
	}
	t, err := launch(cmd, cancel, c.Idle > 0)
	if err != nil {
		return nil, err
	}
	t.key = key
	if err := t.within(ctx, openTimeout, func() error { return t.handshake(bin, h, hello) }); err != nil {
		t.cancel()
		t.close()
		return nil, t.detail(err)
	}
	return t, nil
}

const openTimeout = 4 * time.Minute

// within runs one exchange and ends the stream if it takes too long or the
// build is cancelled.
func (t *transport) within(ctx context.Context, limit time.Duration, exchange func() error) error {
	timer := time.AfterFunc(limit, t.cancel)
	stop := context.AfterFunc(ctx, t.cancel)
	err := exchange()
	intime := timer.Stop()
	if !stop() && err == nil {
		err = context.Cause(ctx)
	}
	if !intime && err == nil {
		err = context.DeadlineExceeded
	}
	return err
}

// launch starts a session process on pipes that can outlive this build.
func launch(cmd *exec.Cmd, cancel func(), keep bool) (*transport, error) {
	if keep {
		// Keep Ctrl-C in the terminal from reaching a session we may keep.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	// Own the read end so Wait can run immediately without closing a
	// buffered worker reply. A helper that inherited the gateway's stdout
	// must not hold the handshake or a compiler read open after it exits.
	var files []*os.File
	fail := func(err error) (*transport, error) {
		closeAll(files)
		cancel()
		return nil, err
	}
	stdin, in, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	files = append(files, stdin, in)
	out, stdout, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	files = append(files, out, stdout)
	log, err := os.CreateTemp("", "gust-session-*")
	if err != nil {
		return fail(err)
	}
	files = append(files, log)
	if err := os.Remove(log.Name()); err != nil {
		return fail(err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, log
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	stdin.Close()
	stdout.Close()
	t := &transport{in: in, out: out, files: []*os.File{in, out, log}, done: make(chan struct{}), cancel: cancel}
	go func() {
		_ = cmd.Wait()
		t.code = cmd.ProcessState.ExitCode()
		if err := out.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
			_ = out.Close()
		}
		close(t.done)
	}()
	return t, nil
}

func (t *transport) handshake(bin binary, h worker.Hello, hello []byte) error {
	in, sent, err := t.prepare(bin, hello)
	if err != nil {
		return err
	}
	t.conn = worker.NewConn(in, t.in)
	if sent {
		return t.conn.AwaitReady(h)
	}
	return t.conn.Start(h)
}
