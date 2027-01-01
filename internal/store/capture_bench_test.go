package store

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

var captureInput = flag.String("capture-input", "", "also benchmark capture of these compiler output bytes")

// Rewrite the source each time. Cloning a dirty file can cost more than
// cloning the same file again once the filesystem has flushed it.
func BenchmarkCapture(b *testing.B) {
	for _, n := range []int{4096, 80 << 10, 12_600_000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			data := make([]byte, n)
			rand.NewChaCha8([32]byte{}).Read(data)
			benchmarkCapture(b, data)
		})
	}
	if *captureInput != "" {
		b.Run("compiler", func(b *testing.B) {
			data, err := os.ReadFile(*captureInput)
			if err != nil {
				b.Fatal(err)
			}
			benchmarkCapture(b, data)
		})
	}
}

func benchmarkCapture(b *testing.B, data []byte) {
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	want := File{Path: "app", Hash: Sum(data), Size: int64(len(data)), Exec: true}
	dir, blob := b.TempDir(), s.Blob(want.Hash)
	path := filepath.Join(dir, want.Path)
	got := make([]byte, len(data)+1)
	b.SetBytes(want.Size)
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		if err := os.WriteFile(path, data, 0700); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		files, err := s.Capture(dir)
		b.StopTimer()
		if err != nil || len(files) != 1 || files[0] != want {
			b.Fatal(files, err)
		}
		in, err := os.Open(blob)
		if err != nil {
			b.Fatal(err)
		}
		n, err := io.ReadFull(in, got)
		in.Close()
		if (err != io.ErrUnexpectedEOF && err != io.EOF) || !bytes.Equal(data, got[:n]) {
			b.Fatal("wrong blob", n, err)
		}
		if err := os.Remove(blob); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
