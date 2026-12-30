package shim

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"gust/internal/store"
)

func Available() bool { return len(payload) > 0 }

// Install exposes the embedded shim under an immutable path. A fully verified
// executable is in place before Zig can observe the path.
func Install(cache string) (string, error) {
	if len(payload) == 0 {
		return "", errors.New("this Gust build has no embedded Zig shim")
	}
	id := store.Sum(payload)
	path := filepath.Join(cache, "shims", id, "zig")
	st, err := os.Lstat(path)
	if err == nil && st.Mode().IsRegular() && st.Mode().Perm() == 0700 && st.Size() == int64(len(payload)) {
		if current, err := os.ReadFile(path); err == nil && store.Sum(current) == id {
			return path, nil
		}
	}
	if err := store.Atomic(path, 0700, func(w io.Writer) error { _, err := w.Write(payload); return err }); err != nil {
		return "", err
	}
	return path, nil
}
