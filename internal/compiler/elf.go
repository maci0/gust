package compiler

import (
	"debug/elf"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

// Interpreter checks host programs for the Linux x86-64 GCC and Rust workers.
// A cross compiler's target architecture does not identify its host binary.
func Interpreter(path string) (string, error) {
	f, err := elf.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Machine != elf.EM_X86_64 {
		return "", errors.New("compiler is not a Linux x86-64 host executable")
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			b, err := io.ReadAll(io.LimitReader(p.Open(), 4096))
			return strings.TrimRight(string(b), "\x00"), err
		}
	}
	return "", errors.New("missing ELF interpreter")
}

type Library struct{ Name, Path string }

func ParseLibraries(data []byte) ([]Library, error) {
	var libs []Library
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "linux-vdso.so.1" {
			continue
		}
		path := fields[0]
		if len(fields) == 4 && fields[1] == "=>" {
			path = fields[2]
		} else if len(fields) != 2 || !filepath.IsAbs(path) {
			return nil, errors.New("unrecognized ELF runtime dependency")
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(fields[0])
		libs = append(libs, Library{Name: name, Path: real})
	}
	return libs, nil
}
