package store

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Grace protects files that a running build may have written but not yet
// recorded in an action. An hour comfortably exceeds the job time limit.
const Grace = time.Hour

// touchAfter limits usage updates to one small write per action and day.
const touchAfter = 24 * time.Hour

type Usage struct {
	Actions int   `json:"actions"`
	Blobs   int   `json:"blobs"`
	Bytes   int64 `json:"bytes"`
}

type entry struct {
	name, path string
	size       int64
	used       time.Time
}

// entries lists only files Gust could have created. A mistaken cache path
// therefore cannot make maintenance report or delete unrelated files.
func (s *Store) entries(kind string, visit func(entry) error) error {
	base := filepath.Join(s.Dir, kind)
	dirs, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || len(d.Name()) != 2 {
			continue
		}
		files, err := os.ReadDir(filepath.Join(base, d.Name()))
		if err != nil {
			return err
		}
		for _, f := range files {
			temporary := strings.HasPrefix(f.Name(), ".gust-")
			if !f.Type().IsRegular() || (!temporary && (!ValidHash(f.Name()) || f.Name()[:2] != d.Name())) {
				continue
			}
			info, err := f.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // Another process finished or removed it.
			}
			if err != nil {
				return err
			}
			if err := visit(entry{f.Name(), filepath.Join(base, d.Name(), f.Name()), info.Size(), info.ModTime()}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e entry) temporary() bool { return !ValidHash(e.name) }

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) Usage() (Usage, error) {
	var u Usage
	err := s.entries("actions", func(e entry) error {
		if !e.temporary() {
			u.Actions++
		}
		u.Bytes += e.size
		return nil
	})
	if err != nil {
		return u, err
	}
	return u, s.entries("blobs", func(e entry) error {
		if !e.temporary() {
			u.Blobs++
		}
		u.Bytes += e.size
		return nil
	})
}

// Verify rehashes every blob and checks every record. It removes damaged
// entries, which turns them into ordinary cache misses.
func (s *Store) Verify() (damaged int, err error) {
	if err := s.entries("blobs", func(e entry) error {
		if e.temporary() {
			return nil
		}
		f, err := Describe(e.path, e.name)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && f.Hash == e.name) {
			return nil
		}
		if err != nil {
			return err
		}
		damaged++
		return remove(e.path)
	}); err != nil {
		return damaged, err
	}
	return damaged, s.entries("actions", func(e entry) error {
		if e.temporary() {
			return nil
		}
		if _, ok := s.Lookup(e.name); ok {
			return nil
		}
		damaged++
		return remove(e.path)
	})
}

// Prune keeps the most recently used actions whose distinct contents fit in
// limit bytes. A concurrent build that loses an entry compiles it again. It
// returns the bytes removed, or only what would be removed in a dry run.
func (s *Store) Prune(limit int64, now time.Time, dry bool) (freed int64, err error) {
	remove := remover(dry, &freed)
	var actions []entry
	stale := func(e entry) bool { return now.Sub(e.used) > Grace }
	if err := s.entries("actions", func(e entry) error {
		if e.temporary() {
			if stale(e) {
				return remove(e)
			}
			return nil
		}
		actions = append(actions, e)
		return nil
	}); err != nil {
		return freed, err
	}
	slices.SortFunc(actions, func(a, b entry) int {
		return cmp.Or(b.used.Compare(a.used), strings.Compare(a.name, b.name))
	})
	keep := map[string]bool{}
	var total int64
	full := false
	for _, a := range actions {
		result, ok := s.read(a.name)
		size := a.size
		fresh := map[string]bool{}
		for _, f := range result.Files {
			if !keep[f.Hash] && !fresh[f.Hash] {
				fresh[f.Hash] = true
				size += f.Size
			}
		}
		// Stop at the first action that does not fit. Skipping ahead would
		// keep old small results in preference to a newer large one.
		full = full || size > limit-total
		if !ok || full {
			if err := remove(a); err != nil {
				return freed, err
			}
			continue
		}
		total += size
		for hash := range fresh {
			keep[hash] = true
		}
	}
	err = s.entries("blobs", func(e entry) error {
		if keep[e.name] || !stale(e) {
			return nil
		}
		return remove(e)
	})
	return freed, err
}

func remover(dry bool, freed *int64) func(entry) error {
	return func(e entry) error {
		if !dry {
			if err := remove(e.path); err != nil {
				return err
			}
		}
		*freed += e.size
		return nil
	}
}

// Clear removes every action, blob and interrupted write.
func (s *Store) Clear(dry bool) (freed int64, err error) {
	for _, kind := range []string{"actions", "blobs"} {
		if err := s.entries(kind, remover(dry, &freed)); err != nil {
			return freed, err
		}
	}
	return freed, nil
}
