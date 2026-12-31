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

	"gust/internal/delta"
	"gust/internal/store"
	"gust/internal/worker"
)

type binary struct {
	id      string
	path    string
	size    int64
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
	return binary{
		id:   file.Hash,
		path: path,
		size: file.Size,
		payload: sync.OnceValues(func() ([]byte, error) {
			return compressBinary(path, file)
		}),
	}, nil
}

func compressBinary(path string, file store.File) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var compressed bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&compressed, gzip.DefaultCompression)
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

func deltaBinary(cacheDir, oldID string, bin binary) ([]byte, bool) {
	if cacheDir == "" || !store.ValidHash(oldID) || bin.path == "" || bin.size <= 0 || bin.size > delta.MaxBytes {
		return nil, false
	}
	oldPath := filepath.Join(cacheDir, "bootstrap", oldID)
	oldBytes, err := os.ReadFile(oldPath)
	if err != nil || store.Sum(oldBytes) != oldID || len(oldBytes) > delta.MaxBytes {
		return nil, false
	}
	newBytes, err := os.ReadFile(bin.path)
	if err != nil || int64(len(newBytes)) != bin.size || store.Sum(newBytes) != bin.id {
		return nil, false
	}
	patch, err := delta.Encode(oldBytes, newBytes)
	if err != nil {
		return nil, false
	}
	return patch, true
}

func cacheBootstrapBinary(cacheDir string, bin binary) {
	if cacheDir == "" || bin.path == "" || !store.ValidHash(bin.id) {
		return
	}
	dir := filepath.Join(cacheDir, "bootstrap")
	dest := filepath.Join(dir, bin.id)
	if st, err := os.Lstat(dest); err == nil && st.Mode().IsRegular() && st.Size() == bin.size {
		return
	}
	data, err := os.ReadFile(bin.path)
	if err != nil || int64(len(data)) != bin.size || store.Sum(data) != bin.id {
		return
	}
	if err := store.Atomic(dest, 0600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}); err != nil {
		return
	}
	// Keep at most the two most recent bootstrap binaries on the client so
	// future worker upgrades can send compact binary deltas without unbounded growth.
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= 2 {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		if !store.ValidHash(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{name: e.Name(), mod: info.ModTime()})
	}
	slices.SortFunc(items, func(a, b item) int {
		if a.name == bin.id {
			return -1
		}
		if b.name == bin.id {
			return 1
		}
		return b.mod.Compare(a.mod)
	})
	for i := 2; i < len(items); i++ {
		_ = os.Remove(filepath.Join(dir, items[i].name))
	}
}

// This script is constant except for a lowercase SHA-256 and decimal sizes.
// It shares the same binary-safe stdin/stdout as the worker that replaces it.
// The client queues the ordinary Hello while the command starts. A cached
// executable reads it directly. On a miss discard exactly that frame, advertise
// a patch-capable predecessor if present, and accept either a delta patch or a
// full gzipped upload before passing a fresh Hello to the verified executable.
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
  prev=""
  for cand in "$base/bin/"*; do
    test -x "$cand" || continue
    name="${cand##*/}"
    case "$name" in %[1]s|.*) continue ;; esac
    if test "${#name}" -eq 64 && "$cand" __patch --probe >/dev/null 2>&1; then
      prev="$name"
      break
    fi
  done
  if test -n "$prev"; then
    echo "GUST-SEND $prev"
  else
    echo GUST-SEND
  fi
  IFS= read -r header
  mode=G
  size="$header"
  case "$header" in
    "P "*) mode=P; size="${header#P }" ;;
    "G "*) mode=G; size="${header#G }" ;;
  esac
  case "$size" in *[!0-9]*|"") exit 1 ;; esac
  tmp=$(mktemp "$base/bin/.upload.XXXXXXXX")
  trap "rm -f \"$tmp\"" EXIT
  if test "$mode" = P && test -n "$prev"; then
    head -c "$size" | "$base/bin/$prev" __patch "$base/bin/$prev" "$tmp"
  else
    head -c "$size" | gzip -d > "$tmp"
  fi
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

func (c Config) connect(ctx context.Context, name string, bin binary, h worker.Hello, cacheDir string) (*transport, error) {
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
	if err := t.handshake(bin, h, hello, cacheDir); err != nil {
		cancel()
		t.close()
		return nil, t.detail(err)
	}
	cacheBootstrapBinary(cacheDir, bin)
	return t, nil
}

func (t *transport) handshake(bin binary, h worker.Hello, hello []byte, cacheDir string) error {
	if _, err := t.in.Write(hello); err != nil {
		return err
	}
	reader := bufio.NewReader(t.out)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	t.conn = worker.NewConn(reader, t.in)
	trimmed := strings.TrimSuffix(string(line), "\n")
	if trimmed == "GUST-HAVE" {
		return t.conn.AwaitReady(h)
	}
	if trimmed == "GUST-SEND" || strings.HasPrefix(trimmed, "GUST-SEND ") {
		oldID := strings.TrimPrefix(trimmed, "GUST-SEND")
		oldID = strings.TrimSpace(oldID)
		if oldID != "" {
			if patch, ok := deltaBinary(cacheDir, oldID, bin); ok {
				if payload, err := bin.payload(); err != nil || len(patch) < len(payload) {
					if _, err := fmt.Fprintf(t.in, "P %d\n", len(patch)); err != nil {
						return err
					}
					if _, err := t.in.Write(patch); err != nil {
						return err
					}
					return t.conn.Start(h)
				}
			}
		}
		payload, err := bin.payload()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(t.in, "G %d\n", len(payload)); err != nil {
			return err
		}
		if _, err := t.in.Write(payload); err != nil {
			return err
		}
		return t.conn.Start(h)
	}
	return errors.New("unexpected response to worker bootstrap")
}
