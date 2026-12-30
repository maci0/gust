package worker

import (
	"bytes"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"gust/internal/store"
)

// Done is evaluated when awaitLock has tried every candidate and is about
// to wait. Tests can release the owner only after observing contention.
type waitingContext struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func (c *waitingContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestSharedUpload(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{{"reuse", false}, {"retry failed upload", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			data := []byte("the same input on both streams")
			file := store.File{Path: "input", Hash: store.Sum(data), Size: int64(len(data))}
			start := func(ctx context.Context) (*Conn, net.Conn, <-chan error) {
				client, server := net.Pipe()
				limit, _ := ctx.Deadline()
				client.SetDeadline(limit)
				server.SetDeadline(limit)
				t.Cleanup(func() { client.Close(); server.Close() })
				result := make(chan error, 1)
				go func() {
					defer server.Close()
					result <- NewConn(server, server).receiveInputs(ctx, s, []store.File{file})
				}()
				return NewConn(client, client), client, result
			}
			receive := func(c *Conn) {
				t.Helper()
				var response answer
				if err := c.recv(&response); err != nil || len(response.Need) != 1 || response.Need[0] != file.Hash {
					t.Fatalf("expected shared input request, got %+v, %v", response, err)
				}
			}
			upload := func(c *Conn) {
				t.Helper()
				if err := c.compress(bytes.NewReader(data), file); err != nil {
					t.Fatal(err)
				}
				if err := c.out.Flush(); err != nil {
					t.Fatal(err)
				}
			}
			first, conn, firstResult := start(ctx)
			receive(first)
			contended := &waitingContext{Context: ctx, waiting: make(chan struct{})}
			second, _, secondResult := start(contended)
			select {
			case <-contended.waiting:
			case <-ctx.Done():
				t.Fatal("second stream did not wait for the first upload")
			}
			if tc.fail {
				conn.Close()
			} else {
				upload(first)
			}
			if err := <-firstResult; (err != nil) != tc.fail {
				t.Fatalf("first upload: %v", err)
			}
			if tc.fail {
				receive(second)
				upload(second)
			}
			if err := <-secondResult; err != nil || !validBlob(s, file) {
				t.Fatalf("second upload: %v", err)
			}
		})
	}
}

func TestCompileCapacity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	limit := compileSlots()
	entered := make(chan struct{}, limit)
	releases := make(chan struct{}, limit)
	defer close(releases)
	results := make(chan error, limit+1)
	for range limit {
		go func() {
			_, err := withCompileSlot(ctx, s, func() (store.Result, error) {
				entered <- struct{}{}
				<-releases
				return store.Result{}, nil
			})
			results <- err
		}()
	}
	for range limit {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("could not occupy all compile slots")
		}
	}
	waiting := &waitingContext{Context: ctx, waiting: make(chan struct{})}
	go func() {
		_, err := withCompileSlot(waiting, s, func() (store.Result, error) {
			return store.Result{}, nil
		})
		results <- err
	}()
	select {
	case <-waiting.waiting:
	case <-ctx.Done():
		t.Fatal("extra compile did not wait")
	}
	for range limit {
		releases <- struct{}{}
	}
	for range limit + 1 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestDisjointUploadsShareFormerShard(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, second := []byte("18"), []byte("3")
	if store.Sum(first)[:2] != store.Sum(second)[:2] {
		t.Fatal("fixture inputs must have shared the old lock shard")
	}
	type pending struct {
		c    *Conn
		file store.File
		done chan error
	}
	start := func(data []byte) pending {
		client, server := net.Pipe()
		deadline, _ := ctx.Deadline()
		client.SetDeadline(deadline)
		server.SetDeadline(deadline)
		t.Cleanup(func() { client.Close(); server.Close() })
		p := pending{
			c:    NewConn(client, client),
			file: store.File{Path: "input", Hash: store.Sum(data), Size: int64(len(data))},
			done: make(chan error, 1),
		}
		go func() {
			defer server.Close()
			p.done <- NewConn(server, server).receiveInputs(ctx, s, []store.File{p.file})
		}()
		var request answer
		if err := p.c.recv(&request); err != nil || len(request.Need) != 1 || request.Need[0] != p.file.Hash {
			t.Fatalf("input request blocked or was invalid: %+v %v", request, err)
		}
		return p
	}
	// Both streams must request their own input before either upload starts.
	a, b := start(first), start(second)
	var uploads sync.WaitGroup
	for p, data := range map[pending][]byte{a: first, b: second} {
		uploads.Go(func() {
			if err := p.c.compress(bytes.NewReader(data), p.file); err != nil {
				t.Error(err)
				return
			}
			if err := p.c.out.Flush(); err != nil {
				t.Error(err)
			}
		})
	}
	uploads.Wait()
	for _, p := range []pending{a, b} {
		if err := <-p.done; err != nil || !validBlob(s, p.file) {
			t.Fatalf("input upload failed: %v", err)
		}
	}
}
