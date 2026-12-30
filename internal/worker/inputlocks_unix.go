//go:build !linux

package worker

import (
	"context"
	"os"
	"path/filepath"

	"gust/internal/store"
)

// On non-Linux Unix systems use one flock per digest. Production workers on
// Linux use byte-range locks and need only one descriptor per transfer.
func lockInputs(ctx context.Context, dir string, files []store.File) (func(), error) {
	var locks []*os.File
	unlock := func() {
		for _, f := range locks {
			f.Close()
		}
	}
	for _, file := range files {
		path := filepath.Join(dir, "blob-"+file.Hash)
		f, err := awaitLock(ctx, func() (*os.File, error) { return tryLock(path) })
		if err != nil {
			unlock()
			return nil, err
		}
		locks = append(locks, f)
	}
	return unlock, nil
}
