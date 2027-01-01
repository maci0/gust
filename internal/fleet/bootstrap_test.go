package fleet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gust/internal/relay"
	"gust/internal/store"
	"gust/internal/worker"
)

func BenchmarkBootstrapCache(b *testing.B) {
	if os.Getenv("GUST_WORKER_BIN") == "" {
		b.Skip("set GUST_WORKER_BIN to a packaged Linux amd64 Gust executable")
	}
	b.Setenv("GUST_CACHE_DIR", b.TempDir())
	bin, err := loadBinary()
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(bin.cacheDir, "bootstrap", bin.id)
	for _, n := range []int{1, 4} {
		b.Run(fmt.Sprintf("workers=%d", n), func(b *testing.B) {
			b.SetBytes(bin.size)
			b.ReportAllocs()
			for b.Loop() {
				var wg sync.WaitGroup
				for range n {
					wg.Go(func() { cacheBootstrapBinary(bin.cacheDir, bin) })
				}
				wg.Wait()
				b.StopTimer()
				if got, err := store.Describe(path, "gust"); err != nil || got.Hash != bin.id || got.Size != bin.size {
					b.Fatalf("bad worker copy: %v %v", got, err)
				}
				if err := os.Remove(path); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}

func TestRejectOversizedSlotGreetingBeforeOpen(t *testing.T) {
	h := worker.Hello{Version: strings.Repeat("\x00", store.MaxRecord/6+1)}
	if _, err := converse(t.Context(), nil, "gust-1", h); err == nil || err.Error() != "control message too large" {
		t.Fatal("oversized worker greeting", err)
	}
}

type greetingSink struct {
	b      bytes.Buffer
	failAt int
}

func (s *greetingSink) Write(p []byte) (int, error) {
	s.failAt--
	if s.failAt == 0 {
		return 0, io.ErrClosedPipe
	}
	return s.b.Write(p)
}

func (*greetingSink) Close() error { return nil }

type cancelOnGreeting struct {
	greetingSink
	cancel context.CancelFunc
}

func (w *cancelOnGreeting) Write(p []byte) (int, error) {
	w.cancel()
	return w.greetingSink.Write(p)
}

func TestCancelledGreetingDiscardsBufferedClient(t *testing.T) {
	for _, running := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// The peer's complete reply is already in the pipe when the pool
		// cancels a speculative dial. Closing the process cannot unwrite it.
		reply := relay.Hello()
		if !running {
			reply = append([]byte("GUST-HAVE\n"), reply...)
		}
		out := &cancelOnGreeting{cancel: cancel}
		tr := transport{in: out, out: io.NopCloser(bytes.NewReader(reply)), cancel: func() {}}
		client, err := tr.greet(ctx, binary{}, running)
		tr.close()
		if !errors.Is(err, context.Canceled) || client != nil || !bytes.Equal(out.b.Bytes(), relay.Hello()) {
			t.Fatalf("running=%v: cancelled handshake returned client=%t, err=%v, wrote %d bytes", running, client != nil, err, out.b.Len())
		}
	}
}

func testUploadGreeting(t *testing.T, bin binary, prompt string, mode byte, payload []byte) {
	t.Helper()
	hello := relay.Hello()
	want := bytes.Join([][]byte{hello, fmt.Appendf(nil, "%c %d\n", mode, len(payload)), payload, hello}, nil)
	for failAt := range 5 {
		out := &greetingSink{failAt: failAt}
		tr := transport{in: out, out: io.NopCloser(io.MultiReader(strings.NewReader(prompt+"\n"), bytes.NewReader(hello))), cancel: func() {}}
		_, err := tr.greet(t.Context(), bin, false)
		if failAt == 0 {
			if err != nil || !bytes.Equal(out.b.Bytes(), want) {
				t.Fatalf("wrong %c upload framing: %v", mode, err)
			}
		} else if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("%c write %d: %v", mode, failAt, err)
		}
	}
}

func TestUploadGreeting(t *testing.T) {
	bin := testBinary(t, "worker")
	payload, err := bin.payload()
	if err != nil {
		t.Fatal(err)
	}
	testUploadGreeting(t, bin, "GUST-SEND", 'G', payload)
	bin.payload = func() ([]byte, error) { return nil, io.ErrUnexpectedEOF }
	for prompt, want := range map[string]string{"GUST-SEND\n": "unexpected EOF", "OTHER\n": "unexpected response to worker bootstrap"} {
		out := &greetingSink{}
		tr := transport{in: out, out: io.NopCloser(strings.NewReader(prompt)), cancel: func() {}}
		if _, err := tr.greet(t.Context(), bin, false); err == nil || err.Error() != want || !bytes.Equal(out.b.Bytes(), relay.Hello()) {
			t.Fatalf("sent bytes after a failed bootstrap: %v", err)
		}
	}
}

type setupWriter struct {
	io.Writer
	total *atomic.Int64
}

func (w setupWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.total.Add(int64(n))
	return n, err
}

// Measure both ends of a new worker session and its first slot over one
// existing gateway. Keep process startup, the binary upload and Zig outside.
func BenchmarkWorkerSetup(b *testing.B) {
	const name = "gust-1"
	b.Setenv("HOME", b.TempDir())
	ctx, cancel := context.WithTimeout(b.Context(), time.Minute)
	defer cancel()
	c := Config{Workers: []string{name}}
	d, err := c.destination(name)
	if err != nil {
		b.Fatal(err)
	}
	bin := binary{id: store.Sum(nil)}
	h := worker.Hello{Protocol: worker.Protocol, Version: "0.17.1", ToolID: store.Sum(nil)}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	var total atomic.Int64
	done := make(chan error, 1)
	go func() {
		done <- relay.Serve(ctx, server, setupWriter{server, &total}, func(r relay.Request) (*relay.Command, error) {
			return relay.Conversation(ctx, func(ctx context.Context, in io.Reader, out io.Writer) error {
				if _, err := io.WriteString(out, "GUST-HAVE\n"); err != nil {
					return err
				}
				return relay.Serve(ctx, in, out, func(relay.Request) (*relay.Command, error) {
					return relay.Conversation(ctx, func(ctx context.Context, in io.Reader, out io.Writer) error {
						return fixtureWorker(ctx, r.Name, in, out)
					}), nil
				})
			}), nil
		})
	}()
	hello := relay.Hello()
	if _, err := client.Write(hello); err != nil {
		b.Fatal(err)
	}
	gateway, err := relay.Connect(client, setupWriter{client, &total})
	if err != nil {
		b.Fatal(err)
	}
	total.Add(-int64(len(hello))) // Exclude the gateway's reply.
	b.ReportAllocs()
	for b.Loop() {
		session, machine, err := d.through(ctx, gateway, bin)
		if err != nil {
			b.Fatal(err)
		}
		slot, err := converse(ctx, machine, name, h)
		if err != nil {
			b.Fatal(err)
		}
		slot.close()
		session.close()
	}
	client.Close()
	if err := <-done; err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(total.Load())/float64(b.N), "wire-B/op")
}
