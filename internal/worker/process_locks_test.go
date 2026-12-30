package worker

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"gust/internal/store"
)

// Each peer stands in for a separate Sortie connection and opens the same
// worker store. Its stderr reports when it reaches a contended store lock.
func TestStoreLockPeer(t *testing.T) {
	mode := os.Getenv("GUST_TEST_LOCK_PEER")
	if mode == "" {
		return
	}
	run := func() error {
		s, err := store.Open(os.Getenv("GUST_TEST_LOCK_STORE"))
		if err != nil {
			return err
		}
		ctx := &waitingContext{Context: t.Context(), waiting: make(chan struct{})}
		go func() {
			select {
			case <-ctx.waiting:
				fmt.Fprintln(os.Stderr, "waiting")
			case <-t.Context().Done():
			}
		}()
		c := NewConn(os.Stdin, os.Stdout)
		switch mode {
		case "upload":
			var f store.File
			if err := c.recv(&f); err != nil {
				return err
			}
			if err := c.receiveInputs(ctx, s, []store.File{f}); err != nil {
				return err
			}
		case "compile":
			if _, err := withCompileSlot(ctx, s, func() (store.Result, error) {
				if err := c.send("entered"); err != nil {
					return store.Result{}, err
				}
				var release bool
				return store.Result{}, c.recv(&release)
			}); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown lock peer mode %q", mode)
		}
		return c.send(answer{})
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0) // Keep the test harness's own output off the protocol stream.
}

type storeLockPeer struct {
	*Conn
	child  *exec.Cmd
	stderr *bufio.Reader
}

func startStoreLockPeer(t *testing.T, ctx context.Context, mode, dir string) storeLockPeer {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestStoreLockPeer$")
	cmd.Env = append(cmd.Environ(), "GUST_TEST_LOCK_PEER="+mode, "GUST_TEST_LOCK_STORE="+dir,
		"GOMAXPROCS=1", "GORACE=atexit_sleep_ms=0")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return storeLockPeer{Conn: NewConn(out, in), child: cmd, stderr: bufio.NewReader(stderr)}
}

func (p storeLockPeer) waiting(t *testing.T) {
	t.Helper()
	if line, err := p.stderr.ReadString('\n'); err != nil || line != "waiting\n" {
		t.Fatalf("expected peer to contend for the shared lock, got %q, %v", line, err)
	}
}

func (p storeLockPeer) finish(t *testing.T) {
	t.Helper()
	var a answer
	if err := p.recv(&a); err != nil || len(a.Need) != 0 {
		t.Fatalf("expected a completion without another input request, got %+v, %v", a, err)
	}
	if err := p.child.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerProcessesShareInputs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	content := []byte("input shared by two physical connections")
	f := store.File{Path: "input", Hash: store.Sum(content), Size: int64(len(content))}
	a := startStoreLockPeer(t, ctx, "upload", dir)
	if err := a.send(f); err != nil {
		t.Fatal(err)
	}
	var request answer
	if err := a.recv(&request); err != nil || len(request.Need) != 1 || request.Need[0] != f.Hash {
		t.Fatalf("expected one input request, got %+v, %v", request, err)
	}
	b := startStoreLockPeer(t, ctx, "upload", dir)
	if err := b.send(f); err != nil {
		t.Fatal(err)
	}
	b.waiting(t)
	if err := a.compress(bytes.NewReader(content), f); err != nil {
		t.Fatal(err)
	}
	if err := a.out.Flush(); err != nil {
		t.Fatal(err)
	}
	a.finish(t)
	b.finish(t)
}

func TestWorkerProcessesShareCompileCapacity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	entered := func(p storeLockPeer) {
		t.Helper()
		var msg string
		if err := p.recv(&msg); err != nil || msg != "entered" {
			t.Fatalf("expected compiler slot, got %q, %v", msg, err)
		}
	}
	a := startStoreLockPeer(t, ctx, "compile", dir)
	entered(a)
	b := startStoreLockPeer(t, ctx, "compile", dir)
	b.waiting(t)
	if err := a.send(true); err != nil {
		t.Fatal(err)
	}
	a.finish(t)
	entered(b)
	if err := b.send(true); err != nil {
		t.Fatal(err)
	}
	b.finish(t)
}
