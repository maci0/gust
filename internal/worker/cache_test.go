package worker

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/store"
)

func cacheExchange(t *testing.T, s *store.Store, req CacheRequest) CacheResult {
	t.Helper()
	h := CacheHello()
	var out bytes.Buffer
	wire := append(packet(t, h), packet(t, req)...)
	if err := Serve(t.Context(), s, bytes.NewReader(wire), &out); err != nil {
		t.Fatal(err)
	}
	c := NewConn(&out, io.Discard)
	if err := c.Start(h); err != nil {
		t.Fatal(err)
	}
	var reply CacheResult
	if err := c.recv(&reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func TestCacheExchange(t *testing.T) {
	s := testStore(t)
	f := artifact("app", "bytes")
	if err := s.Put(f, strings.NewReader("bytes")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(store.Sum([]byte("first")), store.Result{Files: []store.File{f}}); err != nil {
		t.Fatal(err)
	}
	u, err := s.Usage()
	if err != nil {
		t.Fatal(err)
	}
	zero, negative, huge := int64(0), int64(-1), int64(1<<62+1)
	for _, req := range []CacheRequest{{}, {Action: "prune"}, {Action: "preview"}, {Action: "clear", Limit: &zero}, {Action: "prune", Limit: &negative}, {Action: "prune", Limit: &huge}, {Action: "stats", Limit: &zero}} {
		if reply := cacheExchange(t, s, req); reply.Error == "" || reply.Usage != nil {
			t.Fatalf("accepted %+v", req)
		}
		if _, err := NewConn(nil, nil).Cache(req); err == nil {
			t.Fatalf("client accepted %+v", req)
		}
	}
	stats := CacheRequest{Action: "stats"}
	preview := CacheRequest{Action: "preview", Limit: &zero}
	prune := CacheRequest{Action: "prune", Limit: &zero}
	for _, req := range []CacheRequest{stats, preview, prune} {
		reply := cacheExchange(t, s, req)
		conn := NewConn(bytes.NewReader(packet(t, reply)), io.Discard)
		r, err := conn.Cache(req)
		if err != nil || r.Usage == nil {
			t.Fatalf("%s: %v %+v", req.Action, err, r)
		}
		if req.Action == "stats" && *r.Usage != u {
			t.Fatal("wrong stats")
		}
		if req.Action == "preview" && (*r.Usage != u || *r.Removed != u.Bytes-f.Size) {
			t.Fatal("preview ignored grace period")
		}
		if req.Action == "prune" && (*r.Usage != (store.Usage{Blobs: 1, Bytes: f.Size}) || *r.Removed != u.Bytes-f.Size) {
			t.Fatal("prune ignored grace period")
		}
	}
}

func TestCacheProtocolFailure(t *testing.T) {
	s := testStore(t)
	h := CacheHello()
	for _, data := range []string{
		`{"Action":"preview","Action":"prune","Limit":0}`,
		`{"Action":"prune","Limit":0,"DryRun":true}`,
		`{"Action":"prune","Limit":0,"Path":"other"}`,
	} {
		wire := append(packet(t, h), packet(t, json.RawMessage(data))...)
		if err := Serve(t.Context(), s, bytes.NewReader(wire), io.Discard); err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
	var out bytes.Buffer
	if err := Serve(t.Context(), s, bytes.NewReader(packet(t, h)), &out); err != io.EOF {
		t.Fatal(err)
	}
	h.Version = "other"
	out.Reset()
	if err := Serve(t.Context(), s, bytes.NewReader(packet(t, h)), &out); err != nil {
		t.Fatal(err)
	}
	if err := NewConn(&out, io.Discard).Start(h); err == nil {
		t.Fatal("accepted incompatible cache version")
	}
	h = CacheHello()
	if err := Serve(t.Context(), s, bytes.NewReader(packet(t, h)), brokenWriter{}); err == nil {
		t.Fatal("ignored failed greeting")
	}
	stats := CacheRequest{Action: "stats"}
	invalid := []CacheResult{{}, {Usage: &store.Usage{Actions: -1}}, {Error: "denied"}, {Usage: &store.Usage{}, Removed: new(int64)}}
	for _, r := range invalid {
		c := NewConn(bytes.NewReader(packet(t, r)), io.Discard)
		if _, err := c.Cache(stats); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	for _, c := range []*Conn{NewConn(bytes.NewReader(nil), io.Discard), NewConn(nil, brokenWriter{})} {
		if _, err := c.Cache(stats); err == nil {
			t.Fatal("accepted broken stream")
		}
	}
	if err := os.Chmod(s.Dir, 0777); err != nil {
		t.Fatal(err)
	}
	if r := cacheExchange(t, s, stats); r.Error == "" {
		t.Fatal("accepted world-writable cache")
	}
	if err := os.Chmod(s.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.Dir, "blobs")); err != nil {
		t.Fatal(err)
	}
	if r := cacheExchange(t, s, stats); r.Error == "" || strings.Contains(r.Error, s.Dir) {
		t.Fatal("bad failure report", r.Error)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
