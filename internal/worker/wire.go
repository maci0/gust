// Package worker exchanges one-shot compiler actions over a full-duplex byte
// stream. Remote methods never accept arbitrary shell commands or file paths
// to read from the client.
package worker

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gust/internal/store"
	"gust/internal/zig"
)

const Protocol = 1

type Hello struct {
	Protocol        int
	Version, ToolID string
}

type Ready struct {
	Error  string
	ToolID string
}

type answer struct {
	Error  string
	Need   []string
	Hit    bool
	Result store.Result
}

type Conn struct {
	in  *bufio.Reader
	out *bufio.Writer
}

func NewConn(in io.Reader, out io.Writer) *Conn {
	return &Conn{bufio.NewReaderSize(in, 128<<10), bufio.NewWriterSize(out, 128<<10)}
}

func (c *Conn) send(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > store.MaxRecord {
		return errors.New("control message too large")
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	if _, err = c.out.Write(hdr[:]); err != nil {
		return err
	}
	if _, err = c.out.Write(data); err != nil {
		return err
	}
	return c.out.Flush()
}

func (c *Conn) recv(value any) error {
	var hdr [4]byte
	if _, err := io.ReadFull(c.in, hdr[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > store.MaxRecord {
		return errors.New("invalid control message length")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c.in, data); err != nil {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(data, value)
}

// Upload a single gzip member per distinct hash. The receiving reader stops
// exactly at the member boundary, leaving the next frame intact.
func (c *Conn) writeFile(path string, f store.File) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewWriterLevel(c.out, gzip.BestSpeed)
	if err != nil {
		return err
	}
	n, err := io.Copy(gz, io.LimitReader(in, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size {
		return fmt.Errorf("size changed for %q", f.Path)
	}
	return gz.Close()
}

func (c *Conn) readFile(s *store.Store, f store.File) error {
	gz, err := gzip.NewReader(c.in)
	if err != nil {
		return err
	}
	defer gz.Close()
	gz.Multistream(false)
	return s.Put(f, gz)
}

func (c *Conn) Start(h Hello) error {
	if err := c.send(h); err != nil {
		return err
	}
	var ready Ready
	if err := c.recv(&ready); err != nil {
		return err
	}
	if ready.Error != "" {
		return errors.New(ready.Error)
	}
	if ready.ToolID != h.ToolID {
		return errors.New("worker toolchain differs")
	}
	return nil
}

type Outcome struct {
	Result         store.Result
	Cached         bool
	Sent, Received int64
}

// Submit is serialized per connection. A worker can request only hashes that
// appeared in this action, never a path of its own choosing.
func (c *Conn) Submit(s *store.Store, p zig.Plan) (Outcome, error) {
	var out Outcome
	if err := c.send(p.Action); err != nil {
		return out, err
	}
	var response answer
	if err := c.recv(&response); err != nil {
		return out, err
	}
	if len(response.Need) > 0 {
		inputs := make(map[string]store.File, len(p.Files))
		for _, f := range p.Files {
			inputs[f.Hash] = f
		}
		for _, hash := range response.Need {
			f, ok := inputs[hash]
			if !ok {
				return out, errors.New("worker requested an undeclared input")
			}
			delete(inputs, hash)
			if err := c.writeFile(filepath.Join(p.Dir, f.Path), f); err != nil {
				return out, err
			}
			out.Sent += f.Size
		}
		if err := c.out.Flush(); err != nil {
			return out, err
		}
		response = answer{}
		if err := c.recv(&response); err != nil {
			return out, err
		}
	}
	if response.Error != "" {
		return out, fmt.Errorf("worker: %s", response.Error)
	}
	if _, err := zig.Parse(response.Result.Reply, p.Version); err != nil {
		return out, err
	}
	if err := store.Validate(response.Result.Files); err != nil {
		return out, err
	}
	for _, f := range response.Result.Files {
		if err := c.readFile(s, f); err != nil {
			return out, err
		}
		out.Received += f.Size
	}
	out.Cached = response.Hit
	out.Result = response.Result
	return out, nil
}
