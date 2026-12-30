package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestoreKeepsOnlyCorrectFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	s, err := Open(filepath.Join(root, "store"))
	if err != nil {
		t.Fatal(err)
	}
	content := map[string]string{"app": "program", "sub/app.pdb": "symbols"}
	var files []File
	for name, text := range content {
		f := File{Path: name, Hash: Sum([]byte(text)), Size: int64(len(text)), Exec: name == "app"}
		if err := s.Put(f, bytes.NewReader([]byte(text))); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	dest, notePath := filepath.Join(root, "o", "digest"), filepath.Join(root, "notes", "digest.json")
	app, pdb := filepath.Join(dest, "app"), filepath.Join(dest, "sub", "app.pdb")
	check := func(when string) {
		t.Helper()
		if err := s.Restore(files, dest, notePath); err != nil {
			t.Fatal(when, err)
		}
		for _, f := range files {
			path := filepath.Join(dest, f.Path)
			data, err := os.ReadFile(path)
			if err != nil || string(data) != content[f.Path] {
				t.Fatalf("%s: %s holds %q, %v", when, f.Path, data, err)
			}
			if info, err := os.Lstat(path); err != nil || info.Mode() != f.Mode() {
				t.Fatalf("%s: %s has mode %v, %v", when, f.Path, info.Mode(), err)
			}
		}
	}
	stamp := func(path string) Stamp {
		t.Helper()
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		return StampOf(info)
	}
	noted := func() bool { _, err := os.Stat(notePath); return err == nil }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	check("new directory")
	first := stamp(app)
	check("just written")
	if stamp(app) != first {
		t.Fatal("rewrote a correct file")
	}
	if noted() {
		t.Fatal("trusted the metadata of a file written a moment ago")
	}
	time.Sleep(Settled + 100*time.Millisecond)
	check("settled")
	if stamp(app) != first || !noted() {
		t.Fatal("did not note a settled, correct file")
	}

	// The note makes reading the files unnecessary, even without the cache.
	blobs := filepath.Join(s.Dir, "blobs")
	do(os.Rename(blobs, blobs+".away"))
	check("noted")
	do(os.Rename(blobs+".away", blobs))

	for when, change := range map[string]func(){
		"same size and modification time": func() {
			info, err := os.Stat(app)
			do(err)
			do(os.WriteFile(app, []byte("PROGRAM"), 0755))
			do(os.Chtimes(app, info.ModTime(), info.ModTime()))
		},
		"other size":  func() { do(os.WriteFile(app, []byte("longer program"), 0755)) },
		"permissions": func() { do(os.Chmod(app, 0600)) },
		"deleted":     func() { do(os.Remove(pdb)) },
		"replaced": func() {
			do(os.WriteFile(pdb+".new", []byte("SYMBOLS"), 0644))
			do(os.Rename(pdb+".new", pdb))
		},
		"symlink": func() {
			other := filepath.Join(root, "other")
			do(os.WriteFile(other, []byte("program"), 0755))
			do(os.Remove(app))
			do(os.Symlink(other, app))
		},
		"damaged note": func() { do(os.WriteFile(notePath, []byte(`{"app":`), 0600)) },
		"note for other content": func() {
			do(os.WriteFile(app, []byte("PROGRAM"), 0755))
			do(os.WriteFile(notePath, []byte(`{"app":{"Hash":"`+files[0].Hash+`"}}`), 0600))
		},
	} {
		change()
		check(when)
	}

	// A symlinked directory must not redirect the check or the restore.
	outside := filepath.Join(root, "outside")
	do(os.Rename(filepath.Join(dest, "sub"), outside))
	do(os.Symlink(outside, filepath.Join(dest, "sub")))
	before := stamp(filepath.Join(outside, "app.pdb"))
	_ = s.Restore(files, dest, notePath)
	if stamp(filepath.Join(outside, "app.pdb")) != before {
		t.Fatal("wrote through a symlinked directory")
	}
}

func BenchmarkOutput(b *testing.B) {
	root := b.TempDir()
	s, err := Open(filepath.Join(root, "store"))
	if err != nil {
		b.Fatal(err)
	}
	data := bytes.Repeat([]byte("debug information "), 12_600_000/18)
	files := []File{{Path: "app", Hash: Sum(data), Size: int64(len(data)), Exec: true}}
	if err := s.Put(files[0], bytes.NewReader(data)); err != nil {
		b.Fatal(err)
	}
	dest, notePath := filepath.Join(root, "o", "digest"), filepath.Join(root, "note")
	b.Run("Rewrite", func(b *testing.B) {
		for b.Loop() {
			if err := s.Stage(files, dest); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Compare", func(b *testing.B) {
		for b.Loop() {
			_ = os.Remove(notePath)
			if err := s.Restore(files, dest, notePath); err != nil {
				b.Fatal(err)
			}
		}
	})
	time.Sleep(Settled + 100*time.Millisecond)
	b.Run("Noted", func(b *testing.B) {
		for b.Loop() {
			if err := s.Restore(files, dest, notePath); err != nil {
				b.Fatal(err)
			}
		}
	})
}
