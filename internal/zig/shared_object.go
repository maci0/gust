package zig

import (
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var versionedSO = regexp.MustCompile(`\.so(?:\.[0-9]+)+$`)

func sharedObject(path string) bool {
	return strings.HasSuffix(path, ".so") || versionedSharedObject(path)
}

func versionedSharedObject(path string) bool {
	return strings.Contains(path, ".so.") && versionedSO.MatchString(path)
}

// Keep the operand verbatim. Zig logs unquoted linker words, so a space
// could hide a second option or make part of this value look like an input.
func runtimePath(path string) bool {
	return path != "" && path[0] != '@' && path[0] != '-' && utf8.ValidString(path) &&
		!strings.ContainsRune(path, 0) && strings.IndexFunc(path, unicode.IsSpace) < 0
}

func (p *Plan) planShared(src *sources) error {
	// zig run loads the executable from its global cache. Replacing it
	// with a build-exe in the project cache can change $ORIGIN.
	if p.Run {
		return errors.New("shared library run requires Zig's original loader path")
	}
	if p.Args[0] != "build-exe" || !slices.ContainsFunc(p.Foreign.Inputs, sharedObject) || slices.Contains(p.Args, "-fallow-so-scripts") {
		return errors.New("unsupported shared library link")
	}
	for i, arg := range p.Args {
		if arg == "-target" && (i+1 == len(p.Args) || p.Args[i+1] != "native" && !strings.Contains(p.Args[i+1], "-linux")) {
			return errors.New("shared library cache requires a Linux target")
		}
		// Cleaning a parent traversal can cross a symlink differently
		// from Zig. Leave this spelling to the original compiler.
		if foreignFile(arg) && slices.Contains(strings.Split(arg, "/"), "..") {
			return errors.New("ambiguous linker input path")
		}
	}
	for _, path := range p.Foreign.Inputs {
		if !sharedObject(path) && filepath.Ext(path) != ".a" && filepath.Ext(path) != ".o" {
			continue
		}
		name, err := src.local(path)
		if err != nil {
			return err
		}
		// Generated inputs are mutable too. Include the digest in the
		// request and verify it again before publishing the executable.
		if err := src.add(name, false, "", nil); err != nil {
			return err
		}
		if !binaryInput(path) {
			return fmt.Errorf("unsupported linker input %q", name)
		}
	}
	p.Foreign.linkCache = p.Cache
	return nil
}

// LLD accepts text scripts even under a versioned .so name. It may not
// report the files they reference. Thin archives also name external files.
func binaryInput(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [8]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && (string(magic[:4]) == elf.ELFMAG || filepath.Ext(path) == ".a" && string(magic[:]) == "!<arch>\n")
}
