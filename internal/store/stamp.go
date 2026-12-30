package store

import (
	"io/fs"
	"syscall"
	"time"
)

// Settled is the age at which a file's timestamps identify its content. A
// file system may record two quick edits with the same time, so the metadata
// of a more recently changed file proves nothing.
const Settled = 2 * time.Second

// Stamp identifies one version of a file without reading it.
type Stamp struct {
	Dev, Ino               uint64
	Size, Modified, Change int64
	Mode                   fs.FileMode
}

func StampOf(info fs.FileInfo) Stamp {
	st := info.Sys().(*syscall.Stat_t)
	return Stamp{uint64(st.Dev), st.Ino, info.Size(), info.ModTime().UnixNano(), changeTime(info), info.Mode()}
}

// SettledAt reports whether the file was already old enough at that time.
func (s Stamp) SettledAt(now time.Time) bool { return now.Sub(time.Unix(0, s.Change)) > Settled }
