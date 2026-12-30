package upgrade

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"gust/internal/report"
)

var errChanged = errors.New("the installed executable changed during the update. Check gust version before retrying")

type target struct {
	path     string
	original os.FileInfo
}

func unchanged(before os.FileInfo, stat func() (os.FileInfo, error)) bool {
	now, err := stat()
	return err == nil && os.SameFile(before, now) && before.Mode() == now.Mode() &&
		before.Size() == now.Size() && before.ModTime().Equal(now.ModTime())
}

func executable() (target, error) {
	path, err := os.Executable()
	if err != nil {
		return target{}, err
	}
	dst, err := inspect(path)
	if err != nil {
		return target{}, err
	}
	if runtime.GOOS == "linux" {
		running, err := os.Stat("/proc/self/exe")
		if err != nil || !os.SameFile(dst.original, running) {
			return target{}, errChanged
		}
	}
	return dst, nil
}

// Updating through a symlink must leave the link intact. Resolve it once,
// then insist the executable at that location retains its original identity.
func inspect(path string) (target, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return target{}, err
	}
	st, err := os.Lstat(real)
	if err != nil {
		return target{}, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 || st.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return target{}, errors.New("expected a regular, unprivileged executable")
	}
	return target{path: real, original: st}, nil
}

// replace is the only write path. Anchor names to the same directory and lock
// the old inode, including for callers who reached it through another link.
func (t target) replace(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("empty replacement executable")
	}
	dir, err := os.OpenRoot(filepath.Dir(t.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(t.path)
	current := func() (os.FileInfo, error) { return dir.Lstat(name) }
	if !unchanged(t.original, current) {
		return errChanged
	}
	old, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer old.Close()
	if err := syscall.Flock(int(old.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return report.New("busy", "Wait for the other update, then run gust version", "another update is running: %w", err)
	}
	if !unchanged(t.original, old.Stat) {
		return errChanged
	}

	tmp := ".gust-update-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("cannot stage an update next to Gust: %w", err)
	}
	defer dir.Remove(tmp)
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(t.original.Mode().Perm()); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	staged, err := f.Stat()
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, staged.Size())); err != nil {
		return err
	}
	want := sha256.Sum256(data)
	if !bytes.Equal(h.Sum(nil), want[:]) {
		return errors.New("staged release checksum mismatch")
	}
	if err := f.Close(); err != nil {
		return err
	}

	if !unchanged(staged, func() (os.FileInfo, error) { return dir.Lstat(tmp) }) ||
		!unchanged(t.original, current) || !unchanged(t.original, func() (os.FileInfo, error) { return os.Lstat(t.path) }) {
		return errChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}
