// Package objectcheck validates compiler outputs without running them.
package objectcheck

import (
	"bytes"
	"debug/elf"
	"errors"
	"fmt"
)

// AMD64Code returns one function's bytes. ELF debug sections contain
// per-run staging paths, so compare the exact exported function bytes.
func AMD64Code(obj []byte, symbol string) ([]byte, error) {
	f, err := elf.NewFile(bytes.NewReader(obj))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if f.Machine != elf.EM_X86_64 || f.Type != elf.ET_REL || f.Class != elf.ELFCLASS64 {
		return nil, errors.New("wrong object target")
	}
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	for _, s := range syms {
		if s.Name != symbol || elf.ST_BIND(s.Info) != elf.STB_GLOBAL || elf.ST_TYPE(s.Info) != elf.STT_FUNC {
			continue
		}
		if s.Size == 0 || int(s.Section) >= len(f.Sections) {
			return nil, errors.New("invalid function section")
		}
		section := f.Sections[s.Section]
		if section.Flags&elf.SHF_EXECINSTR == 0 {
			return nil, errors.New("function in non-code section")
		}
		data, err := section.Data()
		if err != nil {
			return nil, err
		}
		start := s.Value - section.Addr
		if start > uint64(len(data)) || s.Size > uint64(len(data))-start {
			return nil, errors.New("bad symbol bounds")
		}
		return data[start : start+s.Size], nil
	}
	return nil, fmt.Errorf("missing exported symbol %s", symbol)
}
