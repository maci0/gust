package zig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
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
	return t.walk(false, func(name string, info fs.FileInfo) error {
		return visit(name, t.toolPath(name), info)
	})
}

func (t Tool) toolPath(name string) string {
	if name == "zig" {
		return t.Exe
	}
	return filepath.Join(t.Lib, filepath.FromSlash(name[len("lib/"):]))
}

func (t Tool) walk(all bool, visit func(name string, info fs.FileInfo) error) error {
	info, err := os.Stat(t.Exe)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("unexpected compiler executable")
	}
	if err := visit("zig", info); err != nil {
		return err
	}
	files, err := libraryFiles(t.Lib, all)
	if err != nil {
		return err
	}
	return files.visit(visit)
}

type libraryTree []libraryFile

type libraryFile struct {
	name     string // lib/ followed by the slash-separated path
	info     fs.FileInfo
	children libraryTree
}

func (files libraryTree) visit(fn func(string, fs.FileInfo) error) error {
	for _, f := range files {
		var err error
		if f.info == nil {
			err = f.children.visit(fn)
		} else {
			err = fn(f.name, f.info)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ReadDir sorts each directory. Fill child slots in parallel, then traverse
// them in place to preserve WalkDir order without a second, global sort.
func libraryFiles(lib string, all bool) (libraryTree, error) {
	var (
		mu    sync.Mutex
		files libraryTree
		errs  []error
		work  sync.WaitGroup
		slots = make(chan struct{}, 8)
		walk  func(string, *libraryTree)
	)
	walk = func(dir string, dst *libraryTree) {
		slots <- struct{}{}
		defer func() { <-slots }()
		entries, err := os.ReadDir(filepath.Join(lib, dir))
		found := make(libraryTree, len(entries))
		*dst = found
		for i, d := range entries {
			if d.IsDir() {
				if all || dir != "" || inToolchain(d.Name()) {
					work.Go(func() { walk(dir+d.Name()+"/", &found[i].children) })
				}
				continue
			}
			info, infoErr := d.Info()
			if infoErr == nil && (!d.Type().IsRegular() || !info.Mode().IsRegular()) {
				infoErr = errors.New("non-regular Zig library entry")
			}
			if infoErr != nil {
				err = errors.Join(err, infoErr)
				break
			}
			found[i] = libraryFile{name: "lib/" + dir + d.Name(), info: info}
		}
		if err != nil {
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}
	}
	work.Go(func() { walk("", &files) })
	work.Wait()
	return files, errors.Join(errs...)
}

// Fingerprint hashes the compiler and eligible stdlib files (content-based across hosts;
// memoized while path/size/mode/ctime match).
func (t Tool) Fingerprint(cache string) (string, error) { return t.fingerprint(cache, false) }

func (t Tool) fingerprint(cache string, all bool) (string, error) {
	h := sha256.New()
	version := "zig-only-v2"
	if all {
		version = "zig-all-v1"
	}
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", version, t.Exe, t.Lib)
	var line []byte
	err := t.walk(all, func(name string, info fs.FileInfo) error {
		st := store.StampOf(info)
		line = append(line[:0], name...)
		line = strconv.AppendInt(append(line, 0), st.Size, 10)
		line = strconv.AppendUint(append(line, '/'), uint64(st.Mode), 10)
		line = strconv.AppendInt(append(line, '/'), st.Modified, 10)
		line = strconv.AppendInt(append(line, '/'), st.Change, 10)
		h.Write(append(line, '\n'))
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
	err = t.walk(all, func(name string, info fs.FileInfo) error {
		line = append(line[:0], name...)
		line = strconv.AppendInt(append(line, 0), info.Size(), 10)
		h.Write(append(line, 0))
		in, err := os.Open(t.toolPath(name))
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
