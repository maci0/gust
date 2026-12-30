package worker

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/rustcompile"
	"gust/internal/store"
	"gust/internal/zig"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func artifact(name, content string) store.File {
	return store.File{Path: name, Hash: store.Sum([]byte(content)), Size: int64(len(content))}
}

// Build protocol messages independently of the compiler adapter.
func zigReply(version string, inputs ...string) []byte {
	var data []byte
	add := func(tag uint32, body []byte) {
		data = binary.LittleEndian.AppendUint32(data, tag)
		data = binary.LittleEndian.AppendUint32(data, uint32(len(body)))
		data = append(data, body...)
	}
	add(0, []byte(version))
	if len(inputs) != 0 {
		add(6, []byte(strings.Join(inputs, "\x00")))
	}
	add(2, make([]byte, 17))
	add(1, make([]byte, 8))
	return data
}

func packet(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := NewConn(nil, &buf).send(v); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func compressed(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := io.WriteString(w, content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func plan(t *testing.T) zig.Plan {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.zig"), []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	return zig.Plan{Dir: dir, Cache: filepath.Join(dir, ".zig-cache"), Action: zig.Action{
		ToolID: store.Sum([]byte("tool")), Version: "0.17.1",
		Args:  []string{"build-obj", "-target", "x86_64-linux-musl", "-mcpu", "baseline", "main.zig"},
		Files: []store.File{artifact("main.zig", "source")},
	}}
}

func TestRejectBrokenFrames(t *testing.T) {
	valid := packet(t, Ready{ToolID: "tool"})
	for i := range len(valid) {
		if err := NewConn(bytes.NewReader(valid[:i]), nil).recv(&Ready{}); err == nil {
			t.Fatalf("accepted frame cut at %d/%d", i, len(valid))
		}
	}
	for _, n := range []uint32{0, store.MaxRecord + 1, ^uint32(0)} {
		wire := binary.BigEndian.AppendUint32(nil, n)
		if err := NewConn(bytes.NewReader(wire), nil).recv(&Ready{}); err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("did not reject illegal length %d before reading body: %v", n, err)
		}
	}
	valid[len(valid)-1] = '!'
	if err := NewConn(bytes.NewReader(valid), nil).recv(&Ready{}); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}

func TestMembersAndFollowingControlMessage(t *testing.T) {
	s := testStore(t)
	var wire bytes.Buffer
	c := NewConn(nil, &wire)
	var files []store.File
	for _, data := range []string{"", strings.Repeat("source", 25000), "next"} {
		f := artifact("input", data)
		path := filepath.Join(t.TempDir(), f.Path)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := c.writeFile(path, f); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if err := c.send(Ready{ToolID: "marker"}); err != nil {
		t.Fatal(err)
	}
	c = NewConn(&wire, nil)
	for _, f := range files {
		if err := c.readFile(s, f); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(s.Blob(f.Hash))
		if err != nil || store.Sum(b) != f.Hash {
			t.Fatalf("bad blob: %v", err)
		}
	}
	var next Ready
	if err := c.recv(&next); err != nil || next.ToolID != "marker" {
		t.Fatalf("lost next frame: %+v %v", next, err)
	}
}

func TestDamagedMembersNeverPublish(t *testing.T) {
	s := testStore(t)
	f := artifact("x", "hello")
	data := compressed(t, "hello")
	bad := slices.Clone(data)
	bad[len(bad)-8] ^= 1
	for _, member := range [][]byte{data[:3], data[:len(data)-1], bad, compressed(t, "hell"), compressed(t, "world"), compressed(t, strings.Repeat("a", 1<<20))} {
		if err := NewConn(bytes.NewReader(member), nil).readFile(s, f); err == nil || s.Has(f) {
			t.Fatal("damaged blob was accepted")
		}
	}
}

func TestRejectAmbiguousWorkerRequestBeforeUpload(t *testing.T) {
	p := plan(t)
	id := p.Files[0].Hash
	s := testStore(t)
	cases := map[string]answer{
		"undeclared":             {Need: []string{store.Sum(nil)}},
		"undeclared after valid": {Need: []string{id, store.Sum(nil)}},
		"duplicate":              {Need: []string{id, id}},
		"error with request":     {Error: "failed", Need: []string{id}},
		"request on hit":         {Hit: true, Need: []string{id}},
		"rejection with hit":     {Hit: true, Error: "failed"},
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		t.Run(name, func(t *testing.T) {
			a := cases[name]
			var sent bytes.Buffer
			c := NewConn(bytes.NewReader(packet(t, a)), &sent)
			out, err := c.Submit(s, p)
			if err == nil || errors.Is(err, ErrAction) || out.Sent != 0 || !bytes.Equal(sent.Bytes(), packet(t, p.Action)) || c.out.Buffered() != 0 {
				t.Fatalf("malformed request accepted or source bytes sent: %+v, %v", out, err)
			}
		})
	}
}

func TestStaleAndEscapingSourcesNeverUpload(t *testing.T) {
	for _, kind := range []string{"edit", "symlink", "parent symlink", "traversal"} {
		t.Run(kind, func(t *testing.T) {
			s, p := testStore(t), plan(t)
			file := filepath.Join(p.Dir, "main.zig")
			outside := t.TempDir()
			other := filepath.Join(outside, "main.zig")
			if err := os.WriteFile(other, []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "edit":
				if err := os.WriteFile(file, []byte("secret"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, file); err != nil {
					t.Fatal(err)
				}
			case "parent symlink":
				if err := os.Symlink(outside, filepath.Join(p.Dir, "linked")); err != nil {
					t.Fatal(err)
				}
				p.Files[0].Path = "linked/main.zig"
			case "traversal":
				p.Files[0].Path = "../main.zig"
			}
			var sent bytes.Buffer
			c := NewConn(bytes.NewReader(packet(t, answer{Need: []string{p.Files[0].Hash}})), &sent)
			out, err := c.Submit(s, p)
			if err == nil || out.Sent != 0 || sent.Len() > len(packet(t, p.Action)) || c.out.Buffered() != 0 {
				t.Fatalf("stale input uploaded: %+v %v", out, err)
			}
		})
	}
}

func TestRejectionPreservesBoundaries(t *testing.T) {
	p, s := plan(t), testStore(t)
	rejected := packet(t, answer{Error: "compile failed"})
	request := packet(t, answer{Need: []string{p.Files[0].Hash}})
	data := bytes.Join([][]byte{rejected, request, rejected}, nil)
	c := NewConn(bytes.NewReader(data), io.Discard)
	for _, size := range []int64{0, p.Files[0].Size} {
		got, err := c.Submit(s, p)
		if !errors.Is(err, ErrAction) || got.Sent != size {
			t.Fatalf("rejection after %d bytes: %+v %v", size, got, err)
		}
	}
	if _, err := c.Submit(s, p); !errors.Is(err, io.EOF) {
		t.Fatalf("trailing response: %v", err)
	}
}

func TestRustCPUFailureIsCompleteRejection(t *testing.T) {
	p, s := plan(t), testStore(t)
	r := answer{Error: "incompatible CPU", Failure: failureRustCPU}
	c := NewConn(bytes.NewReader(packet(t, r)), io.Discard)
	_, err := c.Submit(s, p)
	if !errors.Is(err, ErrAction) || !errors.Is(err, rustcompile.ErrCPU) {
		t.Fatalf("CPU error must be handled as a complete action rejection: %v", err)
	}
}

func TestNoSecondRequest(t *testing.T) {
	p, s := plan(t), testStore(t)
	need := packet(t, answer{Need: []string{p.Files[0].Hash}})
	for _, next := range []answer{{Need: []string{p.Files[0].Hash}}, {Hit: true}, {Error: "failed", Need: []string{"extra"}}} {
		c := NewConn(bytes.NewReader(append(slices.Clone(need), packet(t, next)...)), io.Discard)
		got, err := c.Submit(s, p)
		if err == nil || errors.Is(err, ErrAction) || got.Sent != p.Files[0].Size {
			t.Fatalf("ambiguous final response: %v %v", got, err)
		}
	}
}

func TestWorkerOutputChecks(t *testing.T) {
	file := artifact("unit.o", "binary")
	p := plan(t)
	cases := map[string]struct {
		version string
		inputs  []string
		ok      bool
	}{
		"normal":             {"0.17.1", []string{"\x05main.zig", "\x02std/std.zig"}, true},
		"legacy":             {"0.16.0", []string{"\x01main.zig", "\x01/cache/tmp/job-123/src/main.zig"}, true},
		"legacy-unknown":     {"0.16.0", []string{"\x01/cache/tmp/job-123/src/unknown.zig"}, false},
		"legacy-mixed-jobs":  {"0.16.0", []string{"\x01/cache/tmp/job-1/src/main.zig", "\x01/cache/tmp/job-2/src/main.zig"}, false},
		"legacy-wrong-root":  {"0.16.0", []string{"\x01/cache/tmp/job-not-a-number/src/main.zig"}, false},
		"unknown":            {"0.17.1", []string{"\x05unknown.zig"}, false},
		"no-project":         {"0.17.1", []string{"\x02std/std.zig"}, false},
		"unverified-runtime": {"0.17.1", []string{"\x05main.zig", "\x02libc/inc.h"}, false},
		"traversal":          {"0.17.1", []string{"\x05main.zig", "\x04b/../builtin.zig"}, false},
		"empty":              {"0.17.1", nil, false},
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		t.Run(name, func(t *testing.T) {
			tt := cases[name]
			s := testStore(t)
			p := p
			p.Version = tt.version
			response := answer{Hit: true, Result: store.Result{Reply: zigReply(tt.version, tt.inputs...), Files: []store.File{file}}}
			wire := append(packet(t, response), compressed(t, "binary")...)
			out, err := NewConn(bytes.NewReader(wire), io.Discard).Submit(s, p)
			if (err == nil) != tt.ok || s.Has(file) != tt.ok || (tt.ok && (!out.Cached || out.Received != file.Size)) {
				t.Fatalf("unexpected result: %+v %v", out, err)
			}
		})
	}
}

// BenchmarkWorkerTransfer sends a repeated mix of small source files and a
// binary-sized payload on the same connection. It measures gzip member setup,
// independently of disk speed, SSH and Zig compilation.
func BenchmarkWorkerTransfer(b *testing.B) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"source", bytes.Repeat([]byte("pub fn f() usize { return 42; }\n"), 32)},
		{"artifact", bytes.Repeat([]byte("0123456789abcdef"), 1<<16)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			c := NewConn(nil, io.Discard)
			f := artifact("file", string(tc.data))
			b.SetBytes(int64(len(tc.data)))
			b.ReportAllocs()
			for b.Loop() {
				if err := c.compress(bytes.NewReader(tc.data), f); err != nil {
					b.Fatal(err)
				}
				if err := c.out.Flush(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
