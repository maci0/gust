// Package resultindex records locations of previously verified results.
// A location is only a candidate for a read-only fetch, never proof of a hit.
package resultindex

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gust/internal/store"
)

const (
	MaxKeys    = 256
	PageSize   = 16
	maxName    = 253
	versionLen = 64
)

var errInvalid = errors.New("invalid result directory request")

// Location identifies one publication. A negative reply for an old version
// must not remove a newer report from the same worker.
type Location struct {
	Name    string
	Version string
}

func (l Location) Valid() bool {
	return validName(l.Name) && store.ValidHash(l.Version)
}

func validName(name string) bool {
	return len(name) > 0 && len(name) <= maxName && !strings.ContainsAny(name, "\x00\r\n")
}

// Directory uses the user's persistent cache root even when an individual
// build selects a disposable artifact store.
type Directory struct{ path string }

func Open(scope string) (Directory, error) {
	if !store.ValidHash(scope) {
		return Directory{}, errInvalid
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return Directory{}, err
	}
	return Directory{filepath.Join(base, "gust", "result-locations-v1", scope)}, nil
}

func (d Directory) folder(key string) (string, error) {
	if d.path == "" || !store.ValidHash(key) {
		return "", errInvalid
	}
	return filepath.Join(d.path, key[:2], key), nil
}

func openFolder(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func (d Directory) Record(ctx context.Context, key, name string) error {
	if !validName(name) {
		return errInvalid
	}
	var nonce [versionLen / 2]byte
	rand.Read(nonce[:])
	return d.update(ctx, key, Location{name, hex.EncodeToString(nonce[:])}, true)
}

func (d Directory) Forget(ctx context.Context, key string, old Location) error {
	if !old.Valid() {
		return errInvalid
	}
	return d.update(ctx, key, old, false)
}

func (d Directory) update(ctx context.Context, key string, loc Location, publish bool) error {
	path, err := d.folder(key)
	if err != nil {
		return err
	}
	if publish {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
	}
	// Keep the directory inode when empty. Locks on replaced files would
	// not serialize simultaneous publishers and conditional invalidations.
	dir, err := openFolder(path)
	if errors.Is(err, fs.ErrNotExist) && !publish {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
	file := filepath.Join(path, store.Sum([]byte(loc.Name)))
	if !publish {
		if current, err := read(file); err == nil && current == loc {
			return os.Remove(file)
		}
		return nil
	}
	return store.Atomic(file, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, loc.Version+"\n"+loc.Name)
		return err
	})
}

func read(file string) (Location, error) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Location{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxName+versionLen+1 {
		return Location{}, errInvalid
	}
	var data [maxName + versionLen + 1]byte
	n, err := io.ReadFull(f, data[:st.Size()])
	if err != nil {
		return Location{}, err
	}
	version, name, _ := strings.Cut(string(data[:n]), "\n")
	loc := Location{name, version}
	if !loc.Valid() || filepath.Base(file) != store.Sum([]byte(name)) {
		return Location{}, errInvalid
	}
	return loc, nil
}

// Scan keeps a cursor only while a key may have another page. Calls are
// serialized by the owner of the request, never by a global index lock.
type Scan struct {
	open map[string]*os.File
}

func (d Directory) Begin(ctx context.Context, keys []string) (*Scan, map[string][]Location, error) {
	if len(keys) == 0 || len(keys) > MaxKeys {
		return nil, nil, errInvalid
	}
	s := &Scan{open: make(map[string]*os.File)}
	first := make(map[string][]Location, len(keys))
	for _, key := range keys {
		if _, ok := first[key]; ok {
			continue
		}
		path, err := d.folder(key)
		if err != nil || ctx.Err() != nil {
			s.Close()
			return nil, nil, errors.Join(err, ctx.Err())
		}
		f, err := openFolder(path)
		if errors.Is(err, fs.ErrNotExist) {
			first[key] = nil
			continue
		}
		if err == nil {
			s.open[key] = f
			first[key], err = s.More(ctx, key)
		}
		if err != nil {
			s.Close()
			return nil, nil, err
		}
	}
	return s, first, nil
}

func (s *Scan) More(ctx context.Context, key string) ([]Location, error) {
	f := s.open[key]
	if f == nil {
		return nil, nil
	}
	var page []Location
	for len(page) < PageSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		names, err := f.Readdirnames(PageSize - len(page))
		for _, name := range names {
			if !store.ValidHash(name) {
				continue
			}
			loc, err := read(filepath.Join(f.Name(), name))
			if err == nil {
				page = append(page, loc)
			}
		}
		if err != nil {
			f.Close()
			delete(s.open, key)
			if !errors.Is(err, io.EOF) {
				return nil, err
			}
			break
		}
	}
	return page, nil
}

func (s *Scan) Close() {
	for key, f := range s.open {
		f.Close()
		delete(s.open, key)
	}
}
