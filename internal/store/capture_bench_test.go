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

// Preserve the original filesystem layout when comparing subsequent
// installs. Rewriting fixture bytes can hide expensive sparse extents.
func BenchmarkInstallCaptured(b *testing.B) {
	if *captureInput == "" {
		b.Skip("set -capture-input to a compiler output on the test filesystem")
	}
	f, err := Describe(*captureInput, "app")
	if err != nil {
		b.Fatal(err)
	}
	for _, method := range []string{"import", "try-clone", "capture"} {
		b.Run(method, func(b *testing.B) {
			s, err := Open(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			switch method {
			case "import":
				err = s.Import(f, *captureInput)
			case "try-clone":
				err = Atomic(s.Blob(f.Hash), 0600, func(w io.Writer) error {
					in, err := os.Open(*captureInput)
					if err != nil {
						return err
					}
					defer in.Close()
					return verifiedClone(w.(*os.File), in, f)
				})
			case "capture":
				_, err = s.captureFile(*captureInput, f.Path, MaxBytes)
			}
			if err != nil {
				b.Fatal(err)
			}
			dest := filepath.Join(b.TempDir(), f.Path)
			for b.Loop() {
				if err := s.Install(f, dest); err != nil {
					b.Fatal(err)
				}
			}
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
