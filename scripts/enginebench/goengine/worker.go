package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"gust/internal/shim"
	"gust/internal/zig"
)

type compilerReply struct{ data bytes.Buffer }

func (r *compilerReply) Write(p []byte) (int, error) {
	if len(p) > shim.MaxReply-r.data.Len() {
		return 0, errors.New("oversized Zig response")
	}
	return r.data.Write(p)
}

func compile(ctx context.Context, dir string, source []byte) ([]byte, error) {
	work, err := os.MkdirTemp(dir, ".job-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	if err := os.WriteFile(filepath.Join(work, "unit.zig"), source, 0600); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "zig", "build-obj", "-Odebug", "-target", "x86_64-linux-musl",
		"-mcpu", "baseline", "-Mroot=unit.zig", "--name", "unit", "--cache-dir", "cache",
		"--build-root", ".", "--listen=-")
	cmd.Dir = work
	cmd.Stdin = bytes.NewReader(zig.UpdateExit[:])
	var output compilerReply
	cmd.Stdout = &output
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("run zig build-obj: %w", err)
	}
	reply := output.data.Bytes()
	report, err := zig.Parse(reply, "0.17.1")
	if err != nil {
		return nil, err
	}
	prefix := recordHead + len(reply)
	data, err := readRegular(filepath.Join(work, "cache", "o", report.Digest, "unit.o"), prefix, maxFrame-1)
	if err != nil {
		return nil, err
	}
	if len(data) == prefix {
		return nil, errors.New("compiler returned an empty object")
	}
	binary.LittleEndian.PutUint32(data[sha256.Size:], uint32(len(reply)))
	copy(data[recordHead:], reply)
	sum := sha256.Sum256(data[sha256.Size:])
	copy(data, sum[:])
	return data, nil
}

func worker(ctx context.Context, dir string, in io.Reader, out io.Writer) error {
	for {
		request, err := readFrame(in, sha256.Size, maxSource+sha256.Size)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		source := request[sha256.Size:]
		hash := sha256.Sum256(source)
		if !bytes.Equal(request[:sha256.Size], hash[:]) {
			return errors.New("source digest mismatch")
		}
		path := cachePath(dir, hash)
		entry, hit, err := lookup(path)
		if err != nil {
			return err
		}
		data := entry.raw
		if !hit {
			data, err = compile(ctx, dir, source)
			if err != nil {
				return err
			}
			if err := publish(path, data); err != nil {
				return err
			}
		}
		if err := writeFrame(out, data, &hit); err != nil {
			return err
		}
	}
}
