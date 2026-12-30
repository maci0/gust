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
	"strings"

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
	return filepath.WalkDir(t.Lib, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if filepath.Dir(path) == t.Lib && !inToolchain(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("non-regular Zig library entry")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(t.Lib, path)
		if err != nil {
			return err
		}
		return visit("lib/"+filepath.ToSlash(rel), path, info)
	})
}

// Fingerprint hashes the executable and eligible library files. Reuse the
// result while every path, size, mode and change timestamp stays the same.
// The fingerprint itself is content based so it also works on another host.
func (t Tool) Fingerprint(cache string) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "zig-only-v2\x00%s\x00%s\x00", t.Exe, t.Lib)
	err := t.WalkToolchain(func(name, path string, info fs.FileInfo) error {
		fmt.Fprintf(h, "%s\x00%d/%d/%d/%d\n", name, info.Size(), info.Mode(), info.ModTime().UnixNano(), changeTime(info))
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
	err = t.WalkToolchain(func(name, path string, info fs.FileInfo) error {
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
