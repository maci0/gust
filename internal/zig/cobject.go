package zig

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"gust/internal/store"
)

// CheckCLibrary runs before the worker opens its cache or asks for source bytes.
func (s *Sources) CheckCLibrary(t Tool, a Action) error {
	if a.CLibrary == "" {
		if isForeign(a.Args) {
			return errors.New("missing Zig C library identity")
		}
		return nil
	}
	if len(a.Args) == 0 || a.Args[0] != "build-obj" || !isForeign(a.Args) {
		return errors.New("invalid Zig C object request")
	}
	id, err := s.library(t)
	if err != nil {
		return err
	}
	if id != a.CLibrary {
		return errors.New("different Zig C library")
	}
	return nil
}

var (
	cDefine    = regexp.MustCompile(`^-D[A-Za-z][A-Za-z0-9_]*(=[0-9]+)?$`)
	cInclude   = regexp.MustCompile(`^#[ \t]*include[ \t]*"([A-Za-z0-9_][A-Za-z0-9_./-]*\.h)"$`)
	cDirective = regexp.MustCompile(`^#[ \t]*(pragma[ \t]+once|define[ \t]+[A-Za-z][A-Za-z0-9_]*([ \t]+[0-9]+)?|include[ \t]*<(stdint|stddef|stdbool|limits|stdarg)\.h>)$`)
	// Reject path and clock macros, hidden reads and ambiguous directives.
	cSensitive = []string{"\x00", "\\", "??", "%:", "/*", "asm", "_Pragma", "__builtin", "__has_", "__FILE", "__BASE_FILE", "__DATE__", "__TIME__", "__TIMESTAMP__"}
)

// tryCObject promotes only a self-contained invocation. All other actions keep
// their original args, foreign cache and local compiler.
func (p *Plan) tryCObject(id string, src *sources) {
	f := p.Foreign
	if p.Args[0] != "build-obj" || f.native || !f.whole || len(f.Inputs) == 0 ||
		len(f.Search) != 0 || len(f.LibDir) != 0 {
		return
	}
	args := slices.Clone(p.Args)
	var moduleEnded bool
	var targets, modules, files, strips, releases int
	for i := 1; i < len(args); i++ {
		arg := args[i]
		// -M consumes the module flags. In particular a later -fstrip
		// leaves this object's debug paths intact.
		if moduleEnded && arg != "--name" && arg != "-lc" {
			return
		}
		switch arg {
		case "--name":
			i++
			if strings.HasPrefix(args[i], "@") || strings.HasPrefix(args[i], "-") {
				return
			}
		case "-target":
			i++
			targets++
			if args[i] != "x86_64-linux-musl" && args[i] != "aarch64-linux-musl" {
				return
			}
		case "-mcpu":
			i++
			if args[i] != "baseline" {
				return
			}
		case "-cflags":
			i++
			for ; i < len(args) && args[i] != "--"; i++ {
				if !cDefine.MatchString(args[i]) && args[i] != "-std=c11" && args[i] != "-std=c17" {
					return
				}
			}
		case "-fstrip":
			strips++
		case "-Osmall", "-Ofast", "-Osafe", "-OReleaseSmall", "-OReleaseSafe", "-OReleaseFast":
			releases++
		case "-lc", "-fPIC", "-fno-PIC":
		default:
			switch {
			case cDefine.MatchString(arg):
			case arg == "-Mroot" || strings.HasPrefix(arg, "-Mroot=") || (!strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, ".zig")):
				modules++
				moduleEnded = strings.HasPrefix(arg, "-M")
			case !strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, ".c"):
				name, err := src.local(arg)
				if err != nil || filepath.Clean(arg) != arg || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "@") {
					return
				}
				args[i] = name
				files++
			default:
				return
			}
		}
	}
	// Even stripped debug-mode C can embed absolute sanitizer source paths.
	if strips != 1 || releases != 1 || targets != 1 || modules > 1 || files != len(f.Inputs) {
		return
	}
	seen := map[string]bool{}
	budget := int64(64 << 20)
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return
	}
	defer root.Close()
	for _, path := range f.Inputs {
		name, err := src.local(path)
		if err != nil || !src.addC(root, name, seen, &budget, 0) {
			return
		}
	}
	manifest, err := src.manifest()
	if err != nil {
		return
	}
	p.CLibrary, p.ToolID, p.Args, p.Files, p.Foreign = p.ToolID, id, args, manifest, nil
}

// A literal quoted include must already exist at the first search candidate.
// No conditional or macro includes, alternate search paths or shadowing.
func (s *sources) addC(root *os.Root, name string, seen map[string]bool, budget *int64, depth int) bool {
	if seen[name] {
		return true
	}
	if depth >= 128 || !safePath(name) || len(s.files) >= store.MaxFiles {
		return false
	}
	full := filepath.Join(s.dir, name)
	actual, err := filepath.EvalSymlinks(full)
	if err != nil || actual != full {
		return false
	}
	info, err := root.Lstat(name)
	// Clang can treat hard-linked headers as one file under #pragma once.
	if err != nil || !info.Mode().IsRegular() || info.Size() > *budget || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return false
	}
	text, ok := readC(root, name, info)
	if !ok {
		return false
	}
	*budget -= info.Size()
	for _, marker := range cSensitive {
		if bytes.Contains(text, []byte(marker)) {
			return false
		}
	}
	file := store.File{Path: name, Hash: store.Sum(text), Size: info.Size(), Exec: info.Mode()&0111 != 0}
	if prior, ok := s.files[name]; ok && prior.Hash != file.Hash {
		return false
	}
	s.files[name] = file
	seen[name] = true
	for line := range bytes.Lines(text) {
		if !bytes.Contains(line, []byte("#")) {
			continue
		}
		line = bytes.TrimSpace(line)
		if cDirective.Match(line) {
			continue
		}
		m := cInclude.FindSubmatch(line)
		if m == nil || !safePath(string(m[1])) || !s.addC(root, filepath.Join(filepath.Dir(name), string(m[1])), seen, budget, depth+1) {
			return false
		}
	}
	return true
}

// Read through the project root and reject replacements or writes between
// discovery and hashing. The extra byte distinguishes growth from EOF.
func readC(root *os.Root, name string, info fs.FileInfo) ([]byte, bool) {
	in, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	defer in.Close()
	text, err := io.ReadAll(io.LimitReader(in, info.Size()+1))
	after, statErr := in.Stat()
	return text, err == nil && statErr == nil && store.StampOf(info) == store.StampOf(after) && int64(len(text)) == info.Size()
}

// Parse and CheckInputs have verified the framing and every read. Zig 0.17
// reports C inputs with absolute paths even when passed relative names.
// Remove the staging prefix before caching or returning the compiler reply.
func relativeCInputs(reply []byte, dir string) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(reply))
	for len(reply) > 0 {
		n := 8 + int(binary.LittleEndian.Uint32(reply[4:]))
		frame := reply[:n]
		reply = reply[n:]
		if binary.LittleEndian.Uint32(frame) != inputsTag {
			out.Write(frame)
			continue
		}
		start := out.Len()
		out.Write(frame[:8])
		for path := range bytes.SplitSeq(frame[8:], []byte{0}) {
			if out.Len() > start+8 {
				out.WriteByte(0)
			}
			if path[0] == 1 && filepath.IsAbs(string(path[1:])) {
				rel, err := filepath.Rel(dir, string(path[1:]))
				if err != nil || !safePath(rel) {
					return nil, errors.New("external C input")
				}
				out.WriteByte(1)
				out.WriteString(rel)
			} else {
				out.Write(path)
			}
		}
		binary.LittleEndian.PutUint32(out.Bytes()[start+4:], uint32(out.Len()-start-8))
	}
	return out.Bytes(), nil
}
