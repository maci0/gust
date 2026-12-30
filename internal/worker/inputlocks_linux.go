package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"gust/internal/store"
)

// F_OFD_SETLK in Linux's UAPI. The syscall package does not expose it on
// all supported architectures.
const linuxOFDSetLK = 37

// One open file description owns all the byte ranges for a transfer. Closing
// it releases every lock, including after a partial reservation or upload.
func lockInputs(ctx context.Context, dir string, files []store.File) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, "input-ranges"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	last := int64(-1)
	for _, file := range files {
		prefix, err := strconv.ParseUint(file.Hash[:16], 16, 64)
		if err != nil {
			f.Close()
			return nil, err
		}
		// The first 63 bits preserve digest ordering and fit in off_t.
		offset := int64(prefix >> 1)
		if offset == last {
			continue
		}
		lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0, Start: offset, Len: 1}
		if err := waitLock(ctx, func() (bool, error) {
			err := syscall.FcntlFlock(f.Fd(), linuxOFDSetLK, &lock)
			if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EINTR) {
				return false, nil
			}
			return err == nil, err
		}); err != nil {
			f.Close()
			return nil, err
		}
		last = offset
	}
	return func() { f.Close() }, nil
}
