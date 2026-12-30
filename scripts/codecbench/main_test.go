package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func member(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	g := gzip.NewWriter(&buf)
	if _, err := g.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSingleGzipMember(t *testing.T) {
	raw := bytes.Repeat([]byte("abc"), 1000)
	good := member(t, raw)
	badCRC := bytes.Clone(good)
	badCRC[len(good)-8] ^= 1
	scratch := make([]byte, len(raw)+1)
	if _, err := decode(good, raw, scratch); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"short": good[:8], "no trailer": good[:len(good)-8], "truncated": good[:len(good)-1],
		"checksum": badCRC, "trailing": append(bytes.Clone(good), 0),
		"second member":      append(bytes.Clone(good), good...),
		"wrong content":      member(t, bytes.Repeat([]byte("xyz"), 1000)),
		"extra decoded byte": member(t, append(bytes.Clone(raw), 0)),
		"too little data":    member(t, raw[1:]),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decode(data, raw, scratch); err == nil {
				t.Fatal("incorrect stream accepted")
			}
		})
	}
}

func TestMeasuredPairs(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 1<<18)
	file := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	compressed := member(t, data)
	digest := sha256.Sum256(data)
	var calls []string
	var counts []int
	fake := func(ctx context.Context, e engine, op, path string, n int) ([]byte, time.Duration, error) {
		if file != path {
			t.Fatal("unexpected input")
		}
		calls = append(calls, e.Name+"/"+op)
		counts = append(counts, n)
		elapsed := time.Second + time.Duration(n)*2*time.Millisecond
		if op == "hash" {
			return digest[:], elapsed, nil
		}
		return compressed, elapsed, nil
	}
	engines := []engine{{Name: "A"}, {Name: "B"}, {Name: "R", Reuse: true}}
	rows, err := measure(t.Context(), engines, file, 2, 1, 100, fake)
	if err != nil {
		t.Fatal(err)
	}
	// At one MiB and 256 KiB per input, each pair uses one and five calls.
	if !reflect.DeepEqual(calls[:10], []string{"B/hash", "A/hash", "A/hash", "A/hash", "B/hash", "B/hash", "B/hash", "B/hash", "A/hash", "A/hash"}) ||
		!reflect.DeepEqual(counts[:10], []int{1, 1, 1, 5, 1, 5, 5, 1, 5, 1}) {
		t.Fatalf("unbalanced pairs: %v %v", calls, counts)
	}
	if calls[10] != "R/gzip-reuse" || len(calls) != 25 {
		t.Fatalf("unexpected compression probes: %v", calls)
	}
	for i, r := range rows {
		if (i < 2 && (r.HashN != 4 || r.HashUS != 2000 || len(r.Hash) != 2)) || (i == 2 && (r.HashN != 0 || len(r.Hash) > 0)) {
			t.Fatalf("invalid hash summary: %+v", r)
		}
		if r.GzipN != 4 || r.GzipUS != 2000 || r.GzipBytes != len(compressed) || len(r.Decode) != 4 {
			t.Fatalf("invalid compression summary: %+v", r)
		}
		if r.RawMS != 20.97152 || r.TransferMS != float64(len(compressed))*.008/100+(2000+r.DecodeUS)/1000 {
			t.Fatalf("incorrect link model: %+v", r)
		}
	}
}

func TestBadResultStopsMeasurement(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"error", "wrong hash", "truncated gzip", "zero speed"} {
		t.Run(mode, func(t *testing.T) {
			b := member(t, []byte("test"))
			_, err := measure(t.Context(), []engine{{Name: "mock"}}, file, 2, 1, 10, func(_ context.Context, _ engine, op, _ string, n int) ([]byte, time.Duration, error) {
				if mode == "error" {
					return nil, 0, errors.New("engine failed")
				}
				if op == "hash" {
					h := sha256.Sum256([]byte("test"))
					if mode == "wrong hash" && n > 1 {
						h[0] ^= 1
					}
					return h[:], time.Second, nil
				}
				if mode == "truncated gzip" && n > 1 {
					return b[:len(b)-1], time.Second, nil
				}
				return b, time.Second, nil
			})
			if err == nil {
				t.Fatal("invalid sample accepted")
			}
		})
	}
}

func TestStatistics(t *testing.T) {
	if median([]int64{43, 9, 1, 2}) != 5.5 {
		t.Fatal("even median")
	}
	if median([]float64{43, 9, 1}) != 9 {
		t.Fatal("odd median")
	}
	if got, p90 := perItem([]sample{{6000, 0}, {0, 8000}, {0, 10000}}, 2); got != 4 || p90 != 5 {
		t.Fatalf("negative pair was removed: %v", got)
	}
}

func TestValidateOptions(t *testing.T) {
	for _, arg := range []string{"--samples=1", "--mbps=NaN", "--mbps=-1", "--mbps=+Inf", "--mib=0"} {
		if err := run([]string{arg}, io.Discard); err == nil {
			t.Errorf("accepted %s", arg)
		}
	}
	good := "flags : sha_ni avx2 \n"
	if !hostFeatures(good + good) {
		t.Fatal("failed all-core check")
	}
	for _, bad := range []string{"", "flags : avx2no sha_ni", good + "flags : avx2", good + "flags : sha_ni"} {
		if hostFeatures(bad) {
			t.Errorf("bad CPU check on %q", bad)
		}
	}
}
