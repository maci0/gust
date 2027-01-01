package fleet

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"gust/internal/relay"
	"gust/internal/store"
	"gust/internal/worker"
)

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
		session, machine, err := c.through(ctx, gateway, name, bin)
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
