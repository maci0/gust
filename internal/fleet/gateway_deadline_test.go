package fleet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"gust/internal/zig"
)

func TestDiscoveryDeadlineWhileOpening(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := New(t.Context(), Config{Workers: []string{"gust-b"}, Via: "gateway"}, nil, zig.Tool{}, "")
		defer p.Close()
		p.binary = func() (binary, error) { return binary{}, nil }
		h := p.reserveRead(0)
		for _, lock := range []*dialLock{&p.gateway.mu, &h.machine.mu} {
			lock.Lock()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			done := make(chan error, 1)
			go func() {
				if lock == &p.gateway.mu {
					_, err := p.openDirectory(ctx, directoryRequest{})
					done <- err
				} else {
					_, err := p.readResult(ctx, h, &resultJob{})
					done <- err
				}
			}()
			synctest.Wait()
			time.Sleep(time.Second)
			synctest.Wait()
			select {
			case err := <-done:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("open: %v", err)
				}
			default:
				t.Error("blocked past the deadline")
			}
			cancel()
			lock.Unlock()
		}
		if h.reads != 0 || h.openError != nil || p.gateway.failed != nil {
			t.Fatal("deadline poisoned the next open")
		}
	})
}

func TestCancelledGatewayStartupCanRetry(t *testing.T) {
	p := fakePool(t, "gust-a")
	behindGateway(t, p)
	marker := filepath.Join(os.Getenv("HOME"), "starting")
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "ssh"), []byte("#!/bin/sh\ntouch_file=$HOME/starting\n: > \"$touch_file\"\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.openDirectory(ctx, directoryRequest{})
		done <- err
	}()
	eventually(t, "gateway startup", func() bool { _, err := os.Stat(marker); return err == nil })
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || p.gateway.failed != nil || p.gateway.opened != 0 {
			t.Fatal("cancelled startup disabled the gateway", err)
		}
	case <-time.After(3 * time.Second):
		p.cancel()
		t.Fatal("gateway ignored request cancellation")
	}
	behindGateway(t, p)
	compiles(t, p)
	logins(t, "relay")
	contacts(t, "gust-a")
}
