package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestSourceFixtures(t *testing.T) {
	seen := map[string]bool{}
	for _, large := range []bool{false, true} {
		for i := range 64 {
			j, data := source(i, large)
			repeat, copy := source(i, large)
			if j.key != repeat.key || !bytes.Equal(data, copy) || len(j.key) != 64 || seen[j.key] {
				t.Fatalf("fixture %d not unique and deterministic", i)
			}
			if !bytes.Contains(data, []byte(j.symbol)) {
				t.Fatalf("missing symbol %s", j.symbol)
			}
			seen[j.key] = true
		}
	}
}

func TestSampleCounters(t *testing.T) {
	for _, tc := range []struct {
		line  string
		valid bool
	}{
		{"7 0 1 100\n", true}, {"7 1 0 100", false}, {"8 0 0 100", false},
		{"7 0 1 -1", false}, {"7 0 1 100 extra", false}, {"", false},
	} {
		err := checkCounts(tc.line, scenario{"partial", 8, 7, 0}, new(sample))
		if (err == nil) != tc.valid {
			t.Fatalf("counts %q: %v", tc.line, err)
		}
	}
}

func TestRejectInvalidObjects(t *testing.T) {
	want := []byte("partial reply")
	raw := record(want, []byte("garbage"))
	for i := 0; i <= len(raw); i++ {
		if _, err := verifyRecord(raw[:i], want, job{}); err == nil {
			t.Fatal("accepted truncated or non-ELF result")
		}
	}
	binary.LittleEndian.PutUint32(raw[32:], ^uint32(0))
	if _, err := verifyRecord(raw, want, job{}); err == nil {
		t.Fatal("accepted forged length")
	}
}

func TestConfigValidation(t *testing.T) {
	c := config{variants: all, scenarios: "client,worker,partial,compile", n: 8, cold: 4, slots: 4, jobs: 32}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"empty", "ZZZ; echo", "", ",", "GGG,-", "GGG,GGG"} {
		c.variants = bad
		if err := c.validate(); err == nil {
			t.Fatalf("unsafe variant %q", bad)
		}
	}
	if !hasFeatures("flags : sha_ni avx2\nflags : sha_ni avx2") || hasFeatures("flags : sha_ni avx2\nflags : avx2") || hasFeatures("flags : sha_ni noavx2") || hasFeatures("") {
		t.Fatal("incorrect CPU feature gate")
	}
}

func TestSavedResults(t *testing.T) {
	m := sample{Variant: "ZGG", Scenario: "client", Host: "local", Slots: 4, Jobs: 4, ClientHits: 4, Bytes: 1024, ReadyUS: 10, WallUS: 100}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readData(bytes.NewReader(data))
	if err != nil || len(got) != 1 || got[0] != m {
		t.Fatalf("roundtrip: %+v %v", got, err)
	}
	if _, err := readData(strings.NewReader(string(data) + "\n{}")); err == nil {
		t.Fatal("accepted invalid second row")
	}
	if _, err := readData(strings.NewReader(string(data) + "\n" + string(data))); err == nil {
		t.Fatal("accepted a duplicate round")
	}
	if _, err := readData(strings.NewReader(strings.Replace(string(data), "client\"", "worker\"", 1))); err == nil {
		t.Fatal("accepted an incorrect cache attribution")
	}
	x := []float64{10, 2, 4, 8}
	if median(x, .5) != 6 || x[0] != 10 {
		t.Fatal("median should leave pairing order intact")
	}
}

func TestBridgeFrames(t *testing.T) {
	wire := []byte{3, 0, 0, 0, 'a', 'b', 'c'}
	var got bytes.Buffer
	err := forward(bytes.NewReader(append(wire, wire...)), &got, func(p []byte) ([]byte, error) { return p, nil })
	if err != nil || !bytes.Equal(got.Bytes(), append(wire, wire...)) {
		t.Fatalf("forwarded %x: %v", got.Bytes(), err)
	}
	for _, bad := range [][]byte{{}, {0, 0, 0, 0}, {1, 0, 0, 4}, wire[:2], wire[:4], wire[:5]} {
		if _, err := frame(bytes.NewReader(bad)); err == nil || errors.Is(err, io.EOF) != (len(bad) == 0) {
			t.Fatalf("invalid frame %x: %v", bad, err)
		}
	}
}

func TestRecordedNetwork(t *testing.T) {
	order := strings.Split(all, ",")
	for _, suffix := range []string{"", "-reverse"} {
		f, err := os.Open("../../docs/reports/engine-network" + suffix + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := readData(f)
		f.Close()
		if err != nil || len(rows) != 128 {
			t.Fatalf("invalid network experiment %q: %d rows, %v", suffix, len(rows), err)
		}
		for i, r := range rows {
			round := i % 64 / len(order)
			want := order[(i+round)%len(order)]
			if r.Host != "network" || r.Round != round || r.Slots != 4 || r.Jobs != 4 ||
				string(r.Variant) != want || r.Scenario != []string{"worker", "compile"}[i/64] ||
				r.Bytes != 4*76480 || r.Large || r.Tuned {
				t.Fatalf("unexpected network measurement %q line %d: %+v", suffix, i+1, r)
			}
		}
		slices.Reverse(order)
	}
}
