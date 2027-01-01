package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidHashAlphabet(t *testing.T) {
	const digits = "0123456789abcdef"
	prefix := strings.Repeat(digits, 4)
	for _, bad := range []string{"", prefix[:63], prefix + "0"} {
		if ValidHash(bad) {
			t.Fatalf("accepted %d hash bytes", len(bad))
		}
	}
	for i := range 256 {
		if ValidHash(prefix[:63]+string([]byte{byte(i)})) != (strings.IndexByte(digits, byte(i)) >= 0) {
			t.Fatalf("wrong result for byte %x", i)
		}
	}
}

func TestVerificationBoundaries(t *testing.T) {
	for _, n := range []int{0, 1, 4096, 32767, 32768, 32769, 131073} {
		data := bytes.Repeat([]byte("a"), n)
		f := File{Path: "out", Hash: Sum(data), Size: int64(n)}
		var out bytes.Buffer
		if err := verifiedCopy(&out, bytes.NewReader(data), f); err != nil || !bytes.Equal(data, out.Bytes()) {
			t.Fatalf("copy %d bytes: %v", n, err)
		}
		in := bytes.NewReader(append(data, 'b', 'c'))
		if err := verifiedCopy(io.Discard, in, f); !errors.Is(err, ErrContent) || in.Len() != 1 {
			t.Fatalf("oversized input at %d: %v, %d bytes left", n, err, in.Len())
		}
		if n > 0 {
			for _, bad := range [][]byte{data[:n-1], bytes.ToUpper(data)} {
				if err := verifiedCopy(io.Discard, bytes.NewReader(bad), f); !errors.Is(err, ErrContent) {
					t.Fatalf("accepted damaged %d-byte input: %v", n, err)
				}
			}
		}
	}
}

func BenchmarkVerify(b *testing.B) {
	data := bytes.Repeat([]byte("Zig object"), 8192)
	f := File{Path: "out.o", Hash: Sum(data), Size: int64(len(data))}
	path := filepath.Join(b.TempDir(), f.Path)
	if err := os.WriteFile(path, data, 0600); err != nil {
		b.Fatal(err)
	}
	b.Run("Hash", func(b *testing.B) {
		for b.Loop() {
			if !ValidHash(f.Hash) {
				b.Fatal("invalid hash")
			}
		}
	})
	b.Run("Describe", func(b *testing.B) {
		for b.Loop() {
			if got, err := Describe(path, f.Path); err != nil || got != f {
				b.Fatal(got, err)
			}
		}
	})
	b.Run("Copy", func(b *testing.B) {
		var in bytes.Reader
		for b.Loop() {
			in.Reset(data)
			if err := verifiedCopy(io.Discard, &in, f); err != nil {
				b.Fatal(err)
			}
		}
	})
}
