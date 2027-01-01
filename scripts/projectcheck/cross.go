package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

var targets = []struct{ label, triple string }{
	{"linux", "aarch64-linux-musl"},
	{"macos", "aarch64-macos"},
	{"windows", "x86_64-windows-gnu"},
	{"wasm", "wasm32-freestanding"},
}

// Inspect relocatable files in memory. Foreign objects never become commands.
func validObject(target string, b []byte) bool {
	r := bytes.NewReader(b)
	switch target {
	case "linux":
		f, err := elf.NewFile(r)
		if err != nil || f.Type != elf.ET_REL || f.Machine != elf.EM_AARCH64 {
			return false
		}
		syms, err := f.Symbols()
		if err != nil {
			return false
		}
		for _, sym := range syms {
			if sym.Name == "projectValue" && sym.Section != elf.SHN_UNDEF {
				return true
			}
		}
	case "macos":
		f, err := macho.NewFile(r)
		if err != nil || f.Type != macho.TypeObj || f.Cpu != macho.CpuArm64 || f.Symtab == nil {
			return false
		}
		for _, sym := range f.Symtab.Syms {
			if sym.Name == "_projectValue" && sym.Sect != 0 {
				return true
			}
		}
	case "windows":
		f, err := pe.NewFile(r)
		if err != nil || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || f.OptionalHeader != nil {
			return false
		}
		for _, sym := range f.Symbols {
			if sym.Name == "projectValue" && sym.SectionNumber > 0 {
				return true
			}
		}
	case "wasm":
		if !bytes.HasPrefix(b, []byte("\x00asm\x01\x00\x00\x00")) {
			return false
		}
		code, link := false, false
		for b = b[8:]; len(b) > 0; {
			kind := b[0]
			size, n := binary.Uvarint(b[1:])
			if n <= 0 || n > 5 || size > uint64(len(b)-1-n) {
				return false
			}
			b = b[1+n:]
			section := b[:size]
			if kind == 10 && len(section) > 1 && section[0] > 0 {
				code = true
			}
			if kind == 0 && bytes.HasPrefix(section, []byte("\x07linking")) && bytes.Contains(section, []byte("\x0cprojectValue")) {
				link = true
			}
			b = b[size:]
		}
		return code && link
	}
	return false
}

func (s *suite) cross(ctx context.Context) error {
	for _, target := range targets {
		path := filepath.Join(s.dir, "target.o")
		for i := range 2 {
			p := phase{name: target.label, cross: true, misses: []string{"probe"}}
			if i > 0 {
				p.name += "-hit"
				p.misses = nil
			}
			args := []string{"build-obj", "probe.zig", "-target", target.triple, "-OReleaseSmall", "-fstrip", "-femit-bin=target.o"}
			r, err := s.invoke(ctx, p, args)
			if err != nil {
				return fmt.Errorf("%s: %w", p.name, err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !validObject(target.label, data) {
				return fmt.Errorf("%s: invalid object or missing projectValue", p.name)
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			r.files = map[string][32]byte{target.label: sha256.Sum256(data)}
			if err := s.compare(target.label, r); err != nil {
				return fmt.Errorf("%s: %w", p.name, err)
			}
		}
	}
	return nil
}
