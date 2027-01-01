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

// Only visit Gust-created files. Keep all lookups relative to the opened root.
func rootedEntries(root *os.Root, visit func(entry) error) error {
	tree := root.FS()
	dirs, err := fs.ReadDir(tree, ".")
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || len(d.Name()) != 2 || strings.Trim(d.Name(), "0123456789abcdef") != "" {
			continue
		}
		files, err := fs.ReadDir(tree, d.Name())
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
			if err := visit(entry{f.Name(), filepath.Join(d.Name(), f.Name()), info.Size(), info.ModTime()}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e entry) temporary() bool { return strings.HasPrefix(e.name, ".gust-") }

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
	records, blobs, err := s.dataRoots()
	if err != nil {
		return 0, err
	}
	defer records.Close()
	defer blobs.Close()
	for _, root := range []*os.Root{blobs, records} {
		err = rootedEntries(root, func(e entry) error {
			return verifyEntry(root, blobs, e, &damaged)
		})
		if err != nil {
			break
		}
	}
	return damaged, err
}

func verifyEntry(root, blobs *os.Root, e entry, damaged *int) error {
	if e.temporary() {
		return nil
	}
	file, err := root.Open(e.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if root == blobs {
		f, err := describeOpen(file, e.name)
		if err != nil || f.Hash == e.name {
			return err
		}
	} else if r, ok := readRecord(file, e.name); ok {
		if !slices.ContainsFunc(r.Files, func(f File) bool {
			info, err := blobs.Lstat(filepath.Join(f.Hash[:2], f.Hash))
			return err != nil || !info.Mode().IsRegular() || info.Size() != f.Size
		}) {
			return nil
		}
	}
	removed, err := removeEntry(root, e)
	if removed {
		*damaged++
	}
	return err
}

func removeEntry(root *os.Root, e entry) (bool, error) {
	err := root.Remove(e.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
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
	records, blobs, err := s.dataRoots()
	if err != nil {
		return u, 0, err
	}
	defer records.Close()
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
		if removed, err := removeEntry(root, e); !removed {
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

// Check both trees before any removal, including when one has been linked
// to an unrelated cache. Hold the descriptors until maintenance finishes.
func (s *Store) dataRoots() (*os.Root, *os.Root, error) {
	records, err := dataRoot(s.Dir, "actions")
	if err != nil {
		return nil, nil, err
	}
	blobs, err := dataRoot(s.Dir, "blobs")
	if err != nil {
		records.Close()
		return nil, nil, err
	}
	return records, blobs, nil
}

// Clear removes every action, blob and interrupted write.
func (s *Store) Clear(dry bool) (freed int64, err error) {
	records, blobs, err := s.dataRoots()
	if err != nil {
		return 0, err
	}
	defer records.Close()
	defer blobs.Close()
	p := prune{dry: dry}
	for _, root := range []*os.Root{records, blobs} {
		err = rootedEntries(root, func(e entry) error {
			return p.account(root, e, root == records, true)
		})
		if err != nil {
			break
		}
	}
	return p.freed, err
}
