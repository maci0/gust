package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// Hello is the first frame on a connection. The caller may have to send it
// before it knows whether the relay is already running.
func Hello() []byte {
	var frame bytes.Buffer
	_ = newWire(nil, &frame).sendJSON(hello, 0, greeting{Version}, nil)
	return frame.Bytes()
}

// Client is the local end of a connection.
type Client struct {
	w     *wire
	alive *flow // carries pings and ends before the bye

	mu      sync.Mutex
	streams map[uint32]*Stream
	next    uint32
	err     error
	handed  bool // the relay confirmed Detach
	left    farewell
	done    chan struct{} // closed when no more frames will be read
}

// Connect waits for the answer to a Hello that was already sent.
func Connect(in io.Reader, out io.Writer) (*Client, error) {
	w := newWire(in, out)
	c := &Client{w: w, alive: newFlow(w, 0), streams: map[uint32]*Stream{}, done: make(chan struct{})}
	k, _, body, err := c.w.receive()
	if err != nil {
		return nil, err
	}
	var g greeting
	if k != hello || json.Unmarshal(body, &g) != nil || g.Version != Version {
		return nil, errors.New("the gateway runs a different relay")
	}
	go c.read()
	go c.ping()
	return c, nil
}

func (c *Client) ping() {
	tick := time.NewTicker(beat)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if c.w.send(ping, 0, nil, c.alive) != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

// Stream is a connection to one command.
type Stream struct {
	*flow
	c       *Client
	started *response
}

func (c *Client) read() {
	defer close(c.done)
	for {
		k, id, body, err := c.w.receive()
		if err == nil && k == bye {
			if err = json.Unmarshal(body, &c.left); err == nil {
				c.handed = true
				c.fail(errors.New("the relay connection was handed over"))
				return
			}
		}
		if err == nil {
			err = c.handle(k, id, body)
		}
		if err != nil {
			c.fail(fmt.Errorf("relay connection lost: %w", err))
			return
		}
	}
}

func (c *Client) handle(k kind, id uint32, body []byte) error {
	c.mu.Lock()
	s := c.streams[id]
	if k == end {
		delete(c.streams, id)
	}
	c.mu.Unlock()
	if s == nil {
		return nil // Frames sent before the relay saw this stream end.
	}
	switch k {
	case opened:
		var r response
		if err := json.Unmarshal(body, &r); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.started != nil {
			return errors.New("relay opened a stream twice")
		}
		s.started = &r
		s.changed.Broadcast()
		return nil
	case data:
		return s.push(body)
	case credit:
		return s.grant(body)
	case end:
		if len(body) > 0 {
			s.fail(fmt.Errorf("worker session ended (%s)", body))
		} else {
			s.fail(io.EOF)
		}
		return nil
	}
	return fmt.Errorf("unexpected relay frame %d", k)
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
	for id, s := range c.streams {
		s.fail(err)
		delete(c.streams, id)
	}
}

// Err returns the reason why the connection can no longer be used.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Open starts a stream. It reports whether the command was already running
// for an earlier stream.
func (c *Client) Open(ctx context.Context, r Request) (*Stream, bool, error) {
	c.mu.Lock()
	if c.err != nil {
		defer c.mu.Unlock()
		return nil, false, c.err
	}
	c.next++
	s := &Stream{flow: newFlow(c.w, c.next), c: c}
	c.streams[s.id] = s
	c.mu.Unlock()
	if err := c.w.sendJSON(open, s.id, r, s.flow); err != nil {
		s.Close()
		return nil, false, err
	}
	stop := context.AfterFunc(ctx, func() { s.fail(context.Cause(ctx)) })
	defer stop()
	s.mu.Lock()
	for s.err == nil && s.started == nil {
		s.changed.Wait()
	}
	started, err := s.started, s.err
	s.mu.Unlock()
	if started == nil {
		s.Close()
		return nil, false, err
	}
	return s, started.Reused, nil
}

func (s *Stream) leave(k kind, err error) error {
	s.c.mu.Lock()
	known := s.c.streams[s.id] == s
	delete(s.c.streams, s.id)
	s.c.mu.Unlock()
	s.fail(err)
	if !known {
		return errors.New("the stream has already ended")
	}
	return s.w.send(k, s.id, nil, nil)
}

// Close ends the command.
func (s *Stream) Close() error {
	_ = s.leave(reset, io.ErrClosedPipe)
	return nil
}

// Keep leaves the command running for a later stream with the same key. Both
// sides must have finished their conversation.
func (s *Stream) Keep() error {
	s.mu.Lock()
	unread := s.held
	s.mu.Unlock()
	if unread > 0 {
		_ = s.Close()
		return errors.New("the stream still has unread data")
	}
	return s.leave(keep, io.ErrClosedPipe)
}

// Detach ends the use of this connection without closing it, so that another
// process can send a Hello on it within the given time. It returns the names of
// all idle commands.
func (c *Client) Detach(ctx context.Context, wait time.Duration) ([]string, error) {
	c.mu.Lock()
	busy, err := len(c.streams), c.err
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if busy > 0 {
		return nil, errors.New("the relay connection is still in use")
	}
	c.alive.fail(io.EOF)
	if err := c.w.sendJSON(bye, 0, parting{int64(wait / time.Second)}, nil); err != nil {
		return nil, err
	}
	select {
	case <-c.done:
		if !c.handed {
			return nil, c.Err()
		}
		return c.left.Idle, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
