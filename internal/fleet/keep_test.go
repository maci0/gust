package fleet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

// keeping runs the keeper inside this process, in a private short directory.
func keeping(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "keep-")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	original := startKeeper
	done := make(chan struct{}, 16)
	started := 0
	startKeeper = func(dir string) error {
		started++
		go func() { _ = Keep(dir); done <- struct{}{} }()
		return nil
	}
	t.Cleanup(func() {
		_, _ = Disconnect()
		for range started {
			<-done
		}
		startKeeper = original
		os.RemoveAll(dir)
	})
}

// next is another command with the same configuration as p.
func next(t *testing.T, p *Pool) *Pool {
	t.Helper()
	n := New(p.ctx, p.config, p.s, zig.Tool{Version: p.hello.Version}, p.hello.ToolID)
	n.binary = p.binary
	t.Cleanup(n.Close)
	return n
}

func keepPool(t *testing.T, names ...string) *Pool {
	t.Helper()
	keeping(t) // Its cleanup must run after the pools are closed.
	p := fakePool(t, names...)
	p.config.Idle = time.Minute
	return p
}

func compiles(t *testing.T, p *Pool) {
	t.Helper()
	// The stand-in completes the protocol and rejects the fixture action.
	if _, _, err := p.Compile(fixturePlan()); !errors.Is(err, worker.ErrAction) {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting until", what)
		}
	}
}

func TestSessionServesLaterCommands(t *testing.T) {
	p := keepPool(t, "gust-1")
	for range 4 {
		compiles(t, p)
		if links := Links(); len(links) > 1 || (len(links) == 1 && !links[0].InUse) {
			t.Fatalf("unexpected sessions during a build: %+v", links)
		}
		p.Close()
		if links := Links(); len(links) != 1 || links[0].InUse || links[0].Worker != "gust-1" {
			t.Fatalf("session was not returned: %+v", links)
		}
		p = next(t, p)
	}
	contacts(t, "gust-1")
}

func TestIdlePoolLeavesKeeperAlone(t *testing.T) {
	p := keepPool(t, "gust-1")
	startKeeper = func(string) error { t.Error("started a keeper without a session"); return nil }
	p.Close()
	contacts(t)
}

func TestDifferentToolchainOpensItsOwnSession(t *testing.T) {
	p := keepPool(t, "gust-1")
	compiles(t, p)
	p.Close()
	p = next(t, p)
	p.hello.ToolID = store.Sum([]byte("another toolchain"))
	compiles(t, p)
	contacts(t, "gust-1", "gust-1")
}

func TestChangedWorkerIsReopened(t *testing.T) {
	p := keepPool(t, "gust-changed")
	compiles(t, p)
	p.Close()
	p = next(t, p)
	compiles(t, p)
	contacts(t, "gust-changed", "gust-changed")
}

func TestInterruptedBuildDropsItsSession(t *testing.T) {
	p := keepPool(t, "gust-1")
	compiles(t, p)
	key := p.hosts[0].slots[0].conn.key
	p.Close()
	borrowed := borrow(t.Context(), key, p.hello)
	if borrowed == nil {
		t.Fatal("could not borrow the kept session")
	}
	// A killed process closes its descriptors without returning the lease.
	borrowed.close()
	eventually(t, "the keeper drops the session", func() bool { return len(Links()) == 0 })
	compiles(t, next(t, p))
	contacts(t, "gust-1", "gust-1")
}

func TestCompetingBuildsNeverShareASession(t *testing.T) {
	p := keepPool(t, "gust-1")
	compiles(t, p)
	p.Close()
	first, second := next(t, p), next(t, p)
	compiles(t, first)
	compiles(t, second)
	compiles(t, first)
	contacts(t, "gust-1", "gust-1")
	second.Close()
	first.Close()
	if links := Links(); len(links) != 1 || links[0].InUse {
		t.Fatalf("expected one idle session, got %+v", links)
	}
}

func TestCanceledBuildCannotReturnABusySession(t *testing.T) {
	p := keepPool(t, "gust-1")
	compiles(t, p)
	p.Close()
	ctx, cancel := context.WithCancel(t.Context())
	p = next(t, p)
	p.ctx = ctx
	compiles(t, p)
	cancel()
	if _, _, err := p.Compile(fixturePlan()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p.Close()
	// Whether select noticed the cancellation before or after taking the
	// slot, a later command must work.
	p.ctx = t.Context()
	compiles(t, next(t, p))
}

func TestOnlyGustStartsKeepers(t *testing.T) {
	if KeeperCommand != "" || startKeeper(t.TempDir()) == nil {
		t.Fatal("a test binary could start copies of itself")
	}
}

func TestIdleSessionExpires(t *testing.T) {
	p := keepPool(t, "gust-1")
	p.config.Idle = time.Second
	compiles(t, p)
	exited := p.hosts[0].slots[0].conn.done
	p.Close()
	if len(Links()) != 1 {
		t.Fatal("session was not kept")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the expired session process is still running")
	}
	eventually(t, "the keeper exits", func() bool {
		c, err := dialKeeper()
		if err == nil {
			c.Close()
		}
		return err != nil
	})
}

func TestDisconnectDuringBuild(t *testing.T) {
	p := keepPool(t, "gust-1")
	compiles(t, p)
	p.Close()
	p = next(t, p)
	compiles(t, p)
	if n, err := Disconnect(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	compiles(t, p)
	contacts(t, "gust-1")
	p.Close()
	if len(Links()) != 0 {
		t.Fatal("a disconnected session came back")
	}
}

func TestOneShotAndUnsafeDirectories(t *testing.T) {
	p := keepPool(t, "gust-1")
	p.config.Idle = 0
	compiles(t, p)
	p.Close()
	if len(Links()) != 0 {
		t.Fatal("kept a session in one-shot mode")
	}
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "gust")
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := keepDir(); err == nil {
		t.Fatal("accepted a directory other users can enter")
	}
	p = next(t, p)
	p.config.Idle = time.Minute
	compiles(t, p)
	p.Close()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if len(Links()) != 0 {
		t.Fatal("used an unsafe directory")
	}
	for _, text := range []string{"soon", "-1s", "1ms", "25h"} {
		if _, err := parseIdle(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}
