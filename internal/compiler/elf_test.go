package compiler

import (
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInterpreterChecksHostArchitecture(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux x86-64 host fixture")
	}
	data, err := os.ReadFile("/usr/bin/env")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the interpreter intact and change just e_machine. Never run it.
	binary.LittleEndian.PutUint16(data[18:], uint16(elf.EM_AARCH64))
	path := filepath.Join(t.TempDir(), "foreign")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Interpreter(path); err == nil || !strings.Contains(err.Error(), "x86-64") {
		t.Fatal("accepted a target executable as a host tool", err)
	}
}

func TestInterpreterRejectsWrongClassAndByteOrder(t *testing.T) {
	for _, tc := range []struct {
		class elf.Class
		data  elf.Data
		order binary.ByteOrder
	}{
		{elf.ELFCLASS32, elf.ELFDATA2LSB, binary.LittleEndian},
		{elf.ELFCLASS64, elf.ELFDATA2MSB, binary.BigEndian},
	} {
		var header [64]byte
		copy(header[:], elf.ELFMAG)
		header[elf.EI_CLASS], header[elf.EI_DATA], header[elf.EI_VERSION] = byte(tc.class), byte(tc.data), 1
		tc.order.PutUint16(header[16:], uint16(elf.ET_EXEC))
		tc.order.PutUint16(header[18:], uint16(elf.EM_X86_64))
		tc.order.PutUint32(header[20:], 1)
		path := filepath.Join(t.TempDir(), "test")
		if err := os.WriteFile(path, header[:], 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Interpreter(path); err == nil || !strings.Contains(err.Error(), "x86-64") {
			t.Fatalf("expected host rejection for %v %v: %v", tc.class, tc.data, err)
		}
	}
}
