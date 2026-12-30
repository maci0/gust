package store

import (
	"encoding/json/v2"
	"io"
	"os"
	"path"
	"path/filepath"
	"time"
)

// verified is the content a file had while its metadata was this stamp.
type verified struct {
	Hash  string
	Stamp Stamp
}

// Restore puts files into dest like Stage, but leaves them alone if they are
// already there. The first time it compares their content and writes a note.
// While the files keep their metadata, that note replaces reading them. A
// missing or damaged note only costs the comparison.
func (s *Store) Restore(files []File, dest, notePath string) error {
	if err := Validate(files); err != nil {
		return err
	}
	var known map[string]verified
	if data, err := os.ReadFile(notePath); err == nil && json.Unmarshal(data, &known) != nil {
		known = nil
	}
	started := time.Now()
	fresh, compared := map[string]verified{}, false
	for _, f := range files {
		stamp, ok := inPlace(f, dest)
		if !ok {
			return s.Stage(files, dest)
		}
		full := filepath.Join(dest, f.Path)
		if known[f.Path] != (verified{f.Hash, stamp}) {
			compared = true
			found, err := Describe(full, f.Path)
			after, still := inPlace(f, dest)
			if err != nil || found.Hash != f.Hash || !still || after != stamp {
				return s.Stage(files, dest)
			}
		}
		if stamp.SettledAt(started) {
			fresh[f.Path] = verified{f.Hash, stamp}
		}
	}
	if compared && len(fresh) > 0 {
		if data, err := json.Marshal(fresh); err == nil {
			_ = Atomic(notePath, 0600, func(w io.Writer) error { _, err := w.Write(data); return err })
		}
	}
	return nil
}

// inPlace returns the metadata of a regular file with the expected size and
// permission to run, reached without following a symlink below dest's parent.
func inPlace(f File, dest string) (Stamp, bool) {
	for dir := path.Dir(f.Path); ; dir = path.Dir(dir) {
		info, err := os.Lstat(filepath.Join(dest, dir))
		if err != nil || !info.IsDir() {
			return Stamp{}, false
		}
		if dir == "." {
			break
		}
	}
	info, err := os.Lstat(filepath.Join(dest, f.Path))
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size || info.Mode() != f.Mode() {
		return Stamp{}, false
	}
	return StampOf(info), true
}
