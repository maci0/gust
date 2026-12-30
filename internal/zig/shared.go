package zig

import (
	"io/fs"
	"os"
	"sync"
	"syscall"
	"time"

	"gust/internal/store"
)

// Sources remembers the source files one build has read, so that actions
// sharing a file read, hash and scan it once. The zero value is ready to use.
// It never outlives its build, and the final input check does not consult it.
type Sources struct {
	mu   sync.Mutex
	seen map[string]*scanned
}

type scanned struct {
	mu    sync.Mutex
	valid bool
	stamp stamp
	file  store.File
	deps  []dependency
	err   error // from the scan, after the imports in deps
}

type dependency struct {
	path   string
	source bool
}

// stamp identifies one version of a file.
type stamp struct {
	dev, ino               uint64
	size, modified, change int64
	mode                   fs.FileMode
}

func stampOf(info fs.FileInfo) stamp {
	st := info.Sys().(*syscall.Stat_t)
	return stamp{uint64(st.Dev), st.Ino, info.Size(), info.ModTime().UnixNano(), changeTime(info), info.Mode()}
}

// A file system may record two quick edits with the same time. A file that
// changed this recently is read again for every action.
const settled = 2 * time.Second

// read returns the file and the imports of a source whose metadata is info.
// Actions that need the same file at the same time wait for one read.
func (s *Sources) read(full, name string, info fs.FileInfo) (store.File, []dependency, error) {
	s.mu.Lock()
	if s.seen == nil {
		s.seen = map[string]*scanned{}
	}
	e := s.seen[full]
	if e == nil {
		e = &scanned{}
		s.seen[full] = e
	}
	s.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	now := stampOf(info)
	if e.valid && e.stamp == now {
		return e.file, e.deps, e.err
	}
	e.valid = false
	started := time.Now()
	data, err := os.ReadFile(full)
	if err != nil {
		return store.File{}, nil, err
	}
	file := store.File{Path: name, Hash: store.Sum(data), Size: int64(len(data))}
	var deps []dependency
	err = imports(data, func(path string, source bool) error {
		deps = append(deps, dependency{path, source})
		return nil
	})
	// Remember it only if the bytes belong to these timestamps.
	after, statErr := os.Lstat(full)
	if statErr == nil && stampOf(after) == now && started.Sub(time.Unix(0, now.change)) > settled {
		e.valid, e.stamp, e.file, e.deps, e.err = true, now, file, deps, err
	}
	return file, deps, err
}
