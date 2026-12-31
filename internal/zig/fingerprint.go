package zig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gust/internal/store"
)

// Pure Zig jobs do not use C runtimes or C++ headers. A compiler report
// referring to any skipped path disqualifies the entire result (CheckInputs).
func inToolchain(name string) bool {
	if !fs.ValidPath(name) || name == "." {
		return false
	}
	part, _, _ := strings.Cut(name, "/")
	switch part {
	case "libc", "libcxx", "libcxxabi", "libtsan", "libunwind":
		return false
	}
	return true
}

// WalkToolchain describes the compiler and the library tree that is eligible
// for pure Zig actions. Empty directories do not affect the identity.
func (t Tool) WalkToolchain(visit func(name, path string, info fs.FileInfo) error) error {
	return t.walk(false, visit)
}

func (t Tool) walk(all bool, visit func(name, path string, info fs.FileInfo) error) error {
	info, err := os.Stat(t.Exe)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("unexpected compiler executable")
	}
	if err := visit("zig", t.Exe, info); err != nil {
		return err
	}
	files, err := libraryFiles(t.Lib, all)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := visit("lib/"+f.name, filepath.Join(t.Lib, filepath.FromSlash(f.name)), f.info); err != nil {
			return err
		}
	}
	return nil
}

type libraryFile struct {
	name  string // relative to the library, with slashes
	order string // sorts a directory's files directly after its name
	info  fs.FileInfo
}

// libraryFiles reads the directories in parallel, because asking the kernel
// about each file is most of the work. The result has the order of WalkDir.
func libraryFiles(lib string, all bool) ([]libraryFile, error) {
	var (
		mu    sync.Mutex
		files []libraryFile
		errs  []error
		work  sync.WaitGroup
		slots = make(chan struct{}, 8)
		walk  func(string)
	)
	walk = func(dir string) {
		slots <- struct{}{}
		defer func() { <-slots }()
		entries, err := os.ReadDir(filepath.Join(lib, dir))
		found := make([]libraryFile, 0, len(entries))
		for _, d := range entries {
			name := path.Join(dir, d.Name())
			if d.IsDir() {
				if all || dir != "" || inToolchain(d.Name()) {
					work.Go(func() { walk(name) })
				}
				continue
			}
			info, infoErr := d.Info()
			if infoErr == nil && !d.Type().IsRegular() {
				infoErr = errors.New("non-regular Zig library entry")
			}
			if infoErr != nil {
				err = errors.Join(err, infoErr)
				break
			}
			found = append(found, libraryFile{name, strings.ReplaceAll(name, "/", "\x00"), info})
		}
		mu.Lock()
		defer mu.Unlock()
		files = append(files, found...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	work.Go(func() { walk("") })
	work.Wait()
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	slices.SortFunc(files, func(a, b libraryFile) int { return strings.Compare(a.order, b.order) })
	return files, nil
}

// Fingerprint hashes the executable and eligible library files. Reuse the
// result while every path, size, mode and change timestamp stays the same.
// The fingerprint itself is content based so it also works on another host.
func (t Tool) Fingerprint(cache string) (string, error) { return t.fingerprint(cache, false) }

func (t Tool) fingerprint(cache string, all bool) (string, error) {
	h := sha256.New()
	version := "zig-only-v2"
	if all {
		version = "zig-all-v1"
	}
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", version, t.Exe, t.Lib)
	err := t.walk(all, func(name, path string, info fs.FileInfo) error {
		fmt.Fprintf(h, "%s\x00%d/%d/%d/%d\n", name, info.Size(), info.Mode(), info.ModTime().UnixNano(), store.StampOf(info).Change)
		return nil
	})
	if err != nil {
		return "", err
	}
	memo := filepath.Join(cache, "support", "fingerprints", hex.EncodeToString(h.Sum(nil)))
	if b, err := os.ReadFile(memo); err == nil && store.ValidHash(string(b)) {
		return string(b), nil
	}
	h.Reset()
	buf := make([]byte, 128<<10)
	err = t.walk(all, func(name, path string, info fs.FileInfo) error {
		fmt.Fprintf(h, "%s\x00%d\x00", name, info.Size())
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		n, err := io.CopyBuffer(h, struct{ io.Reader }{in}, buf)
		if err == nil && n != info.Size() {
			return errors.New("toolchain changed while hashing")
		}
		return err
	})
	if err != nil {
		return "", err
	}
	id := hex.EncodeToString(h.Sum(nil))
	return id, store.Atomic(memo, 0600, func(w io.Writer) error { _, err := io.WriteString(w, id); return err })
}
