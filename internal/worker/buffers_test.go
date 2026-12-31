package worker

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTransferBufferLengths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blob")
	data := transferFixture()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	size := int64(len(data))
	for _, want := range []int64{size, size + 1, size - 1, 0, -1, size} {
		got, err := readTransfer(path, want)
		if want != size {
			if err == nil || got != nil {
				t.Fatalf("accepted %d bytes as %d", size, want)
			}
			continue
		}
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("read %d bytes: %v", size, err)
		}
		clear(got)
		releaseBuffer(got)
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if got, err := readTransfer(path, 0); err != nil || len(got) != 0 {
		t.Fatalf("empty blob: %v", err)
	}
}

func TestConcurrentTransferBuffers(t *testing.T) {
	for range 6 {
		t.Run("stream", func(t *testing.T) {
			t.Parallel()
			data := transferFixture()
			path := filepath.Join(t.TempDir(), "blob")
			for i := range 8 {
				data[0] = byte(i)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				got, err := readTransfer(path, int64(len(data)))
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("read %d: %v", i, err)
				}
				clear(got)
				releaseBuffer(got)
			}
		})
	}
}
