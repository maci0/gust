package worker

import (
	"fmt"
	"io"
	"os"

	"gust/internal/delta"
)

// A transfer needs two buffers at once. Never block another stream for
// scratch space, and retain at most 32 MiB across all connections.
var spareBuffers = make(chan []byte, 2)

func takeBuffer(n int) []byte {
	if n >= 64<<10 && n <= 16<<20 {
		select {
		case buf := <-spareBuffers:
			if cap(buf) >= n {
				return buf[:n]
			}
		default:
		}
	}
	return nil
}

func releaseBuffer(buf []byte) {
	if cap(buf) < 64<<10 || cap(buf) > 16<<20 {
		return
	}
	select {
	case spareBuffers <- buf:
	default:
	}
}

// readTransfer rejects both short and growing files. The caller must verify
// the digest and release the returned buffer when all uses have finished.
func readTransfer(path string, size int64) ([]byte, error) {
	if size < 0 || size > delta.MaxBytes {
		return nil, delta.ErrTooLarge
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	buf := takeBuffer(int(size))
	if buf == nil {
		buf = make([]byte, size)
	}
	if _, err := io.ReadFull(in, buf); err != nil {
		releaseBuffer(buf)
		return nil, fmt.Errorf("read %d-byte blob: %w", size, err)
	}
	var extra [1]byte
	if n, err := in.Read(extra[:]); n != 0 || err != io.EOF {
		releaseBuffer(buf)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("blob exceeds expected size of %d bytes", size)
	}
	return buf, nil
}
