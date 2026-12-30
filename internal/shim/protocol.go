// Package shim defines the private, single-request Unix socket between a Zig
// compiler entry point and the coordinator that started the build.
package shim

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// The length prefix is little endian, like Zig's compiler protocol. A zero
// response length explicitly requests native execution. Exact reads matter:
// closing a Unix socket with an unread delimiter can reset the other end.
const (
	MaxRequest = 4 << 20
	MaxReply   = 32 << 20
	Ack        = byte(1)
)

func write(w io.Writer, data []byte, limit int) error {
	if len(data) > limit {
		return errors.New("oversized shim frame")
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	_, err := w.Write(data)
	return err
}

func read(r io.Reader, limit int) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n > uint32(limit) {
		return nil, errors.New("oversized shim frame")
	}
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

func WriteRequest(w io.Writer, dir string, args []string) error {
	return write(w, []byte(dir+"\x00"+strings.Join(args, "\x00")), MaxRequest)
}

func ReadRequest(r io.Reader) (string, []string, error) {
	data, err := read(r, MaxRequest)
	if err != nil {
		return "", nil, err
	}
	dir, args, ok := strings.Cut(string(data), "\x00")
	if !ok || dir == "" || args == "" || strings.Count(args, "\x00") > 128<<10 {
		return "", nil, errors.New("invalid shim request")
	}
	return dir, strings.Split(args, "\x00"), nil
}

func ReadReply(r io.Reader) ([]byte, error) { return read(r, MaxReply) }

// Reply waits for proof that the shim delivered the bytes to the build
// runner. A disconnected shim cannot silently turn a measured hit into a
// second compiler invocation.
func Reply(c io.ReadWriter, data []byte) error {
	if err := write(c, data, MaxReply); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var ack [1]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		return err
	}
	if ack[0] != Ack {
		return errors.New("missing shim acknowledgment")
	}
	return nil
}
