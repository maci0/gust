package worker

import (
	"bytes"
	"os"
	"testing"

	"gust/internal/store"
)

// BenchmarkOutputDigest isolates one of the mandatory verification passes.
func BenchmarkOutputDigest(b *testing.B) {
	_, edited := transferPair(b)
	want := store.Sum(edited)
	b.SetBytes(int64(len(edited)))
	for b.Loop() {
		if store.Sum(edited) != want {
			b.Fatal("unstable output digest")
		}
	}
}

// BenchmarkWorkerRoundTrip exercises both stores and both ends of the stream.
// Repeat the requested fetch without running compiler actions or SSH.
func BenchmarkWorkerRoundTrip(b *testing.B) {
	raw, edited := transferPair(b)
	open := func() *store.Store {
		s, err := store.Open(b.TempDir())
		if err != nil {
			b.Fatal(err)
		}
		return s
	}
	source, dest := open(), open()
	put := func(s *store.Store, data []byte) store.File {
		f := store.File{Path: "out", Hash: store.Sum(data), Size: int64(len(data))}
		if err := s.Put(f, bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
		return f
	}
	base := put(source, raw)
	put(dest, raw)
	f := put(source, edited)
	path := source.Blob(f.Hash)
	allowed := map[string]store.File{base.Hash: base}
	var stream bytes.Buffer
	tx, rx := NewConn(nil, &stream), NewConn(&stream, nil)
	b.ReportAllocs()
	for b.Loop() {
		if err := tx.writeOutputBlob(source, path, f, []string{base.Hash}); err != nil {
			b.Fatal(err)
		}
		if err := tx.out.Flush(); err != nil {
			b.Fatal(err)
		}
		if err := rx.readBlob(dest, f, allowed); err != nil {
			b.Fatal(err)
		}
	}
	if tx.outBytes() != rx.inBytes() {
		b.Fatal("unconsumed wire bytes")
	}
	got, err := os.ReadFile(dest.Blob(f.Hash))
	if err != nil || !bytes.Equal(got, edited) {
		b.Fatalf("wrong reconstructed bytes: %v", err)
	}
	b.ReportMetric(float64(tx.outBytes())/float64(b.N), "wire-B/op")
}
