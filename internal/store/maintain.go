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

// Grace protects in-flight files not yet referenced by an action (exceeds job timeout).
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

// entries lists only Gust-created files so misconfigured cache paths spare unrelated files.
func (s *Store) entries(kind string, visit func(entry) error) error {
	return entriesIn(filepath.Join(s.Dir, kind), os.ReadDir, visit)
}

func entriesIn(base string, readDir func(string) ([]os.DirEntry, error), visit func(entry) error) error {
	dirs, err := readDir(base)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || len(d.Name()) != 2 || strings.Trim(d.Name(), "0123456789abcdef") != "" {
			continue
		}
		files, err := readDir(filepath.Join(base, d.Name()))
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

func (e entry) temporary() bool { return strings.HasPrefix(e.name, ".gust-") }

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) Usage() (Usage, error) {
	var u Usage
	for _, kind := range []string{"actions", "blobs"} {
		root, err := dataRoot(s.Dir, kind)
		if err != nil {
			return u, err
		}
		err = rootedEntries(root, func(e entry) error {
			u.count(e, kind == "actions")
			return nil
		})
		root.Close()
		if err != nil {
			return u, err
		}
	}
	return u, nil
}

func (u *Usage) count(e entry, action bool) {
	u.Bytes += e.size
	if e.temporary() {
		return
	}
	if action {
		u.Actions++
	} else {
		u.Blobs++
	}
}

// Verify rehashes blobs and validates records, deleting corrupt entries so they miss.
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

// Prune retains MRU actions whose distinct blobs fit in limit bytes (safe during builds;
// dryRun reports removable bytes without deleting).
func (s *Store) Prune(limit int64, now time.Time, dry bool) (freed int64, err error) {
	_, freed, err = s.PruneUsage(limit, now, dry)
	return freed, err
}

// PruneUsage counts the surviving entries during eviction, or the original
// entries during a preview. Open both data roots before the first removal.
func (s *Store) PruneUsage(limit int64, now time.Time, dry bool) (u Usage, freed int64, err error) {
	if limit < 0 {
		return u, 0, errors.New("negative cache size")
	}
	records, err := dataRoot(s.Dir, "actions")
	if err != nil {
		return u, 0, err
	}
	defer records.Close()
	blobs, err := dataRoot(s.Dir, "blobs")
	if err != nil {
		return u, 0, err
	}
	defer blobs.Close()
	p := prune{dry: dry}
	var actions []entry
	stale := func(e entry) bool { return now.Sub(e.used) > Grace }
	if err := rootedEntries(records, func(e entry) error {
		if e.temporary() {
			return p.account(records, e, true, stale(e))
		}
		actions = append(actions, e)
		return nil
	}); err != nil {
		return p.usage, p.freed, err
	}
	keep, err := p.retain(records, actions, limit)
	if err == nil {
		err = rootedEntries(blobs, func(e entry) error {
			return p.account(blobs, e, false, !keep[e.name] && stale(e))
		})
	}
	return p.usage, p.freed, err
}

type prune struct {
	dry   bool
	usage Usage
	freed int64
}

func (p *prune) account(root *os.Root, e entry, action, evict bool) error {
	if evict && !p.dry {
		if err := root.Remove(e.path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
	}
	if evict {
		p.freed += e.size
	}
	if !evict || p.dry {
		p.usage.count(e, action)
	}
	return nil
}

func (p *prune) retain(records *os.Root, actions []entry, limit int64) (map[string]bool, error) {
	slices.SortFunc(actions, func(a, b entry) int {
		return cmp.Or(b.used.Compare(a.used), strings.Compare(a.name, b.name))
	})
	keep := map[string]bool{}
	var total int64
	full := false
	for _, a := range actions {
		// Once full, no older record can affect the retained set.
		if full || a.size > limit-total {
			full = true
			if err := p.account(records, a, true, true); err != nil {
				return nil, err
			}
			continue
		}
		file, err := records.Open(a.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result, ok := readRecord(file, a.name)
		size := a.size
		fresh := map[string]bool{}
		for _, f := range result.Files {
			if !keep[f.Hash] && !fresh[f.Hash] {
				fresh[f.Hash] = true
				size += f.Size
			}
		}
		// Stop at first overflow to avoid keeping older small entries over newer large ones.
		full = size > limit-total
		if err := p.account(records, a, true, !ok || full); err != nil {
			return nil, err
		}
		if !ok || full {
			continue
		}
		total += size
		for hash := range fresh {
			keep[hash] = true
		}
	}
	return keep, nil
}

func dataRoot(dir, kind string) (*os.Root, error) {
	path := filepath.Join(dir, kind)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("cache data must be in real directories")
	}
	return openSameDirectory(path, info)
}

func openSameDirectory(path string, info os.FileInfo) (*os.Root, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if current, err := root.Stat("."); err != nil || !os.SameFile(info, current) {
		root.Close()
		return nil, errors.New("cache directory changed during maintenance")
	}
	return root, nil
}

func rootedEntries(root *os.Root, visit func(entry) error) error {
	tree := root.FS()
	return entriesIn(".", func(dir string) ([]os.DirEntry, error) {
		return fs.ReadDir(tree, dir)
	}, visit)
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
