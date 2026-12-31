package fleet

import (
	"context"
	wire "encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

// Re-execute the native test binary as a small protocol peer. The stand-in
// never launches a real worker or consults an SSH login or Sortie session.
func TestWorkerPeer(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" || os.Getenv("FLEET_TEST_BIN") == "" {
		return
	}
	name := os.Args[len(os.Args)-1]
	read := func() []byte {
		var n uint32
		if err := wire.Read(os.Stdin, wire.BigEndian, &n); err == io.EOF {
			os.Exit(0)
		} else if err != nil {
			os.Exit(2)
		}
		n &^= 1 << 31
		if n > 1<<20 {
			os.Exit(2)
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(os.Stdin, buf); err != nil {
			os.Exit(3)
		}
		return buf
	}
	send := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			os.Exit(4)
		}
		if _, err := os.Stdout.Write(wire.BigEndian.AppendUint32(nil, uint32(len(data)))); err != nil {
			os.Exit(5)
		}
		if _, err := os.Stdout.Write(data); err != nil {
			os.Exit(6)
		}
	}
	var hello worker.Hello
	if err := json.Unmarshal(read(), &hello); err != nil || hello.Protocol != worker.Protocol {
		os.Exit(7)
	}
	if name == "gust-early" {
		if _, err := io.WriteString(os.Stdout, "GUST-HAVE\n"); err != nil {
			os.Exit(9)
		}
	}
	if name == "gust-wrong" {
		hello.ToolID = store.Sum([]byte("wrong tool"))
	}
	send(worker.Ready{ToolID: hello.ToolID})
	for {
		_ = read()
		if name == "gust-drop" {
			os.Exit(8)
		}
		send(map[string]string{"e": "fixture rejected this job"})
	}
}

func fakePool(t *testing.T, names ...string) *Pool {
	t.Helper()
	dir := isolatedConfig(t)
	t.Setenv("PATH", dir)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLEET_TEST_BIN", exe)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	const cli = `#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$3" = -- || exit 91
echo "$2" >> "$HOME/contacts"
case "$2" in
    gust-down) echo "fixture unavailable" >&2; exit 92 ;;
    gust-lost) exec /bin/bash -c 'exec 3<&0; read -t 5 -r ignored <&3 2>/dev/null & exit 93' ;;
esac
if test "$2" = gust-early; then
    # The peer responds only after receiving a full Hello. A client that
    # waits for GUST-HAVE before sending it cannot complete this test.
    exec "$FLEET_TEST_BIN" -test.run='^TestWorkerPeer$' -- "$2"
fi
echo GUST-HAVE
exec "$FLEET_TEST_BIN" -test.run='^TestWorkerPeer$' -- "$2"
`
	if err := os.WriteFile(filepath.Join(dir, "sortie"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	p := New(ctx, Config{Workers: names, Sortie: "sortie"}, s, zig.Tool{Version: "0.17.1"}, store.Sum(nil))
	p.binary = sync.OnceValues(func() (binary, error) { return binary{id: store.Sum(nil)}, nil })
	t.Cleanup(p.Close)
	return p
}

func contacts(t *testing.T, want ...string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "contacts"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if !slices.Equal(strings.Fields(string(got)), want) {
		t.Fatalf("contacts %q, expected %v", got, want)
	}
}

func fixturePlan() zig.Plan {
	return zig.Plan{Action: zig.Action{
		ToolID: store.Sum(nil), Version: "0.17.1", Args: []string{"build-obj", "input.zig"},
		Files: []store.File{{Path: "input.zig", Hash: store.Sum(nil)}},
	}}
}

func TestLazyAndClosed(t *testing.T) {
	p := fakePool(t, "gust-1", "gust-2")
	p.binary = func() (binary, error) { t.Fatal("idle pool inspected a binary"); return binary{}, nil }
	p.Close()
	p.Close()
	contacts(t)
}

func TestNoWorkers(t *testing.T) {
	p := fakePool(t)
	if len(p.Check()) != 0 {
		t.Fatal("unexpected worker in empty pool")
	}
	if _, name, err := p.Compile(fixturePlan()); err == nil || name != "" {
		t.Fatalf("empty pool selected %q, %v", name, err)
	}
	contacts(t)
}

func TestCheckOrder(t *testing.T) {
	p := fakePool(t, "gust-down", "gust-2", "gust-wrong")
	for range 2 {
		got := p.Check()
		if len(got) != 3 || got[0] == nil || !strings.Contains(got[0].Error(), "fixture unavailable") ||
			got[1] != nil || got[2] == nil || !strings.Contains(got[2].Error(), "toolchain differs") {
			t.Fatalf("unexpected statuses: %v", got)
		}
	}
}

func TestHandshakeStartsBeforeBootstrapReply(t *testing.T) {
	p := fakePool(t, "gust-early")
	if err := p.Check()[0]; err != nil {
		t.Fatalf("worker could not read the initial handshake: %v", err)
	}
	_, _, err := p.Compile(fixturePlan())
	if !errors.Is(err, worker.ErrAction) {
		t.Fatalf("lost action frame after pipelined handshake: %v", err)
	}
	contacts(t, "gust-early")
}

func TestRetireOnlyFailedTransports(t *testing.T) {
	p := fakePool(t, "gust-drop", "gust-ok")
	_, name, err := p.Compile(fixturePlan())
	if name != "gust-drop" || err == nil || errors.Is(err, worker.ErrAction) {
		t.Fatalf("unexpected transport result %q %v", name, err)
	}
	contacts(t, "gust-drop")
	for range 4 {
		_, name, err = p.Compile(fixturePlan())
		if name != "gust-ok" || !errors.Is(err, worker.ErrAction) {
			t.Fatalf("expected healthy connection after failed job, got %q %v", name, err)
		}
	}
	contacts(t, "gust-drop", "gust-ok")
}

func TestEveryWorkerFailed(t *testing.T) {
	p := fakePool(t, "gust-down", "gust-drop")
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, name, err := p.Compile(fixturePlan())
			if err == nil || errors.Is(err, context.DeadlineExceeded) || name == "" {
				t.Errorf("worker retries failed to stop cleanly: %q %v", name, err)
			}
		})
	}
	wg.Wait()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "contacts"))
	if err != nil {
		t.Fatal(err)
	}
	opened := strings.Fields(string(data))
	slices.Sort(opened)
	if !slices.Equal(opened, []string{"gust-down", "gust-drop"}) {
		t.Fatalf("failed workers repeatedly contacted: %q", opened)
	}
}

func TestStoppedBeforeDispatch(t *testing.T) {
	p := fakePool(t, "gust-unused")
	p.binary = func() (binary, error) { t.Fatal("canceled build prepared a worker binary"); return binary{}, nil }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.ctx = ctx
	for range 10 {
		_, _, err := p.Compile(fixturePlan())
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	contacts(t)
}

func TestExitedTransportWithInheritedStdout(t *testing.T) {
	// A gateway can exit while a subprocess still has its stdout open.
	// The child reads until stdin closes, with a five-second safety bound.
	p := fakePool(t, "gust-lost")
	done := make(chan error, 1)
	go func() { _, _, err := p.Compile(fixturePlan()); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("connection survived a dead gateway")
		}
	case <-time.After(3 * time.Second):
		t.Error("gateway exit did not interrupt the blocked handshake")
		<-done
	}
}

func TestAffinitySelectsPreferredIdleWorker(t *testing.T) {
	p := fakePool(t, "gust-1", "gust-2", "gust-3")
	job := fixturePlan()
	job.Name = "east"
	p.recordAffinity(job, "gust-3")

	w, _, err := p.acquire(job)
	if err != nil || w.name != "gust-3" {
		t.Fatalf("acquire preferred worker: got %v (%v), want gust-3", w, err)
	}
	// While gust-3 is busy, another job for the same target falls through to an
	// idle worker immediately without blocking.
	w2, _, err := p.acquire(job)
	if err != nil || w2.name != "gust-1" {
		t.Fatalf("acquire fallback worker: got %v (%v), want gust-1", w2, err)
	}
	p.release(w)
	p.release(w2)

	// Affinity persists across Pool instances sharing the same cache dir.
	p2 := New(t.Context(), p.config, p.s, zig.Tool{Version: "0.17.1"}, store.Sum(nil))
	w3, _, err := p2.acquire(job)
	if err != nil || w3.name != "gust-3" {
		t.Fatalf("persisted affinity: got %v (%v), want gust-3", w3, err)
	}
	p2.release(w3)
}
