package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"gust/internal/shim"
	"gust/internal/store"
)

const (
	maxSource  = 16 << 20
	maxFrame   = 64 << 20
	recordHead = sha256.Size + 4
)

type key = [sha256.Size]byte

func cachePath(dir string, hash key) string {
	return filepath.Join(dir, hex.EncodeToString(hash[:]))
}

// Prefix space lets a source or object be read directly into the final frame.
func readRegular(path string, prefix, limit int) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > int64(limit-prefix) {
		return nil, fmt.Errorf("invalid file type or size: %s", filepath.Base(path))
	}
	data := make([]byte, prefix+int(st.Size()))
	if _, err := io.ReadFull(f, data[prefix:]); err != nil {
		return nil, err
	}
	return data, nil
}

type record struct {
	raw   []byte
	reply []byte
	size  int
}

func verifyRecord(data []byte) (record, error) {
	if len(data) <= recordHead || len(data) > maxFrame {
		return record{}, errors.New("invalid record size")
	}
	n := int(binary.LittleEndian.Uint32(data[sha256.Size:]))
	if n <= 0 || n > shim.MaxReply || n >= len(data)-recordHead {
		return record{}, errors.New("missing compiler reply or object")
	}
	sum := sha256.Sum256(data[sha256.Size:])
	if !bytes.Equal(sum[:], data[:sha256.Size]) {
		return record{}, errors.New("cache checksum mismatch")
	}
	return record{data, data[recordHead : recordHead+n], len(data) - recordHead - n}, nil
}

// A cache miss is absence only. A bad entry must invalidate the experiment.
func lookup(path string) (record, bool, error) {
	data, err := readRegular(path, 0, maxFrame)
	if errors.Is(err, os.ErrNotExist) {
		return record{}, false, nil
	}
	if err != nil {
		return record{}, false, err
	}
	entry, err := verifyRecord(data)
	return entry, err == nil, err
}

func publish(path string, data []byte) error {
	return store.Atomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func readFrame(in io.Reader, min, max int) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(in, header[:]); err != nil {
		return nil, err
	}
	size := int(binary.LittleEndian.Uint32(header[:]))
	if size < min || size > max {
		return nil, fmt.Errorf("invalid engine frame length %d", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(in, data); err != nil {
		// Only EOF at a frame boundary terminates a persistent worker.
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return data, nil
}

// Worker responses have a leading hit byte. Keep the object out of a second
// allocation by sending it directly from its validated cache record.
func writeFrame(out io.Writer, data []byte, hit *bool) error {
	var header [5]byte
	n := 4
	if hit != nil {
		n++
		if *hit {
			header[4] = 1
		}
	}
	size := len(data) + n - 4
	if size > maxFrame {
		return errors.New("engine frame too large")
	}
	binary.LittleEndian.PutUint32(header[:], uint32(size))
	if _, err := out.Write(header[:n]); err != nil {
		return err
	}
	_, err := out.Write(data)
	return err
}
