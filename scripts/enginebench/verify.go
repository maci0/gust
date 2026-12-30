package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"gust/internal/zig"
)

const version = "0.17.1"

type job struct {
	name, key, symbol string
	text              []byte
}

func source(i int, large bool) (job, []byte) {
	symbol := fmt.Sprintf("gust_unit_%d", i)
	src := []byte(fmt.Sprintf("export fn %s() usize { return %d; }\n", symbol, 1000+i))
	if large {
		src = []byte(fmt.Sprintf("export fn %s(n: u32) u32 { return n + %d; }\n", symbol, 1000+i))
	}
	id := sha256.Sum256(src)
	return job{name: fmt.Sprintf("unit%d.zig", i), key: hex.EncodeToString(id[:]), symbol: symbol}, src
}

// Inspect code instead of executing objects. ELF debug sections contain
// per-run staging paths, so compare the exact exported function bytes.
func machineCode(obj []byte, symbol string) ([]byte, error) {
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

func record(reply, obj []byte) []byte {
	data := make([]byte, 36, len(reply)+len(obj)+36)
	binary.LittleEndian.PutUint32(data[32:], uint32(len(reply)))
	data = append(append(data, reply...), obj...)
	sum := sha256.Sum256(data[32:])
	copy(data, sum[:])
	return data
}

func verifyRecord(raw, reply []byte, j job) (int, error) {
	if len(raw) < 36 {
		return 0, errors.New("short cache record")
	}
	sum := sha256.Sum256(raw[32:])
	if !bytes.Equal(sum[:], raw[:32]) {
		return 0, errors.New("wrong record checksum")
	}
	n := int(binary.LittleEndian.Uint32(raw[32:]))
	if n >= len(raw)-36 || n != len(reply) || !bytes.Equal(raw[36:36+n], reply) {
		return 0, errors.New("cache reply and shim reply differ")
	}
	if _, err := zig.Parse(reply, version); err != nil {
		return 0, err
	}
	obj := raw[36+n:]
	code, err := machineCode(obj, j.symbol)
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(code, j.text) {
		return 0, errors.New("code differs from original Zig")
	}
	return len(obj), nil
}

type suite struct {
	root, project, seed string
	jobs                []job
	bins                map[string]string
	slots               int
	large               bool
	network             bool
}

func parallel(ctx context.Context, count, slots int, fn func(context.Context, int) error) error {
	jobs := make(chan int, count)
	for i := range count {
		jobs <- i
	}
	close(jobs)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var first sync.Once
	var e error
	for range min(slots, count) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				if err := fn(ctx, i); err != nil {
					first.Do(func() { e = fmt.Errorf("job %d: %w", i, err); cancel() })
					return
				}
			}
		})
	}
	wg.Wait()
	if e != nil {
		return e
	}
	return ctx.Err()
}

// Seed both levels outside timed sections with reference objects built
// directly by the same Zig installation, independently of either engine.
func (s *suite) prepare(ctx context.Context, count int) error {
	s.project = filepath.Join(s.root, "project")
	s.seed = filepath.Join(s.root, "reference")
	for _, dir := range []string{s.project, s.seed} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	s.jobs = make([]job, count)
	return parallel(ctx, count, s.slots, func(ctx context.Context, i int) error {
		j, src := source(i, s.large)
		if err := os.WriteFile(filepath.Join(s.project, j.name), src, 0600); err != nil {
			return err
		}
		d, err := os.MkdirTemp(s.root, "direct-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(d)
		if err := os.WriteFile(filepath.Join(d, "unit.zig"), src, 0600); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, "zig", "build-obj", "-Odebug", "-target", "x86_64-linux-musl", "-mcpu", "baseline", "-Mroot=unit.zig", "--name", "unit", "--cache-dir", "cache", "--build-root", ".", "--listen=-")
		cmd.Dir = d
		cmd.Stdin = bytes.NewReader(zig.UpdateExit[:])
		cmd.Stderr = os.Stderr
		reply, err := cmd.Output()
		if err != nil {
			return err
		}
		info, err := zig.Parse(reply, version)
		if err != nil {
			return err
		}
		obj, err := os.ReadFile(filepath.Join(d, "cache", "o", info.Digest, "unit.o"))
		if err != nil {
			return err
		}
		j.text, err = machineCode(obj, j.symbol)
		if err != nil {
			return err
		}
		s.jobs[i] = j
		return os.WriteFile(filepath.Join(s.seed, j.key), record(reply, obj), 0600)
	})
}
