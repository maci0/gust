package main

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/scripts/internal/zigcheck"
)

func TestCoverageRejectsRegressions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*zigcheck.Trace)
	}{
		{"correct", nil},
		{"missing", func(tr *zigcheck.Trace) { delete(tr.Actions, "part0") }},
		{"lost-embed", func(tr *zigcheck.Trace) {
			delete(tr.Actions, "computed")
			tr.Passes = append(tr.Passes, zigcheck.Event{Name: "computed", Reason: "computed import or embedded file"})
		}},
		{"lost-consumer", func(tr *zigcheck.Trace) {
			delete(tr.Actions, "consumer")
			tr.Passes = append(tr.Passes, zigcheck.Event{Name: "consumer", Reason: `unsupported argument "-rpath"`})
		}},
		{"local-fallback", func(tr *zigcheck.Trace) { e := tr.Actions["part0"]; e.Event = "local"; tr.Actions["part0"] = e }},
		{"retry", func(tr *zigcheck.Trace) { tr.Retries = []zigcheck.Event{{Event: "retry"}} }},
		{"stale-key", func(tr *zigcheck.Trace) { e := tr.Actions["part0"]; e.Key = "old"; tr.Actions["part0"] = e }},
		{"unexpected-worker", func(tr *zigcheck.Trace) { e := tr.Actions["part0"]; e.Worker = "gust-other"; tr.Actions["part0"] = e }},
		{"lost-hit", func(tr *zigcheck.Trace) { e := tr.Actions["fixed"]; e.Event = "local"; tr.Actions["fixed"] = e }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := suite{options: options{size: 1}, route: "worker", names: []string{"gust-1"}, keys: map[string]string{"part0": "old"}, used: map[string][]string{}}
			tr := zigcheck.Trace{Actions: map[string]zigcheck.Event{}}
			for name, cmd := range map[string]string{"computed": "build-exe", "generator": "build-exe", "capp": "build-exe", "consumer": "build-exe", "fixed": "build-lib", "dynamic": "build-lib"} {
				s.keys[name] = "key-" + name
				tr.Actions[name] = zigcheck.Event{Event: "hit", Command: cmd, Key: s.keys[name], Cached: true}
			}
			tr.Actions["part0"] = zigcheck.Event{Event: "remote", Command: "build-exe", Key: "new", Received: 1, Worker: "gust-1"}
			if tc.change != nil {
				tc.change(&tr)
			}
			err := s.coverage(phase{name: "shared", misses: []string{"part0"}}, tr)
			if (err != nil) != (tc.change != nil) {
				t.Fatalf("coverage result: %v", err)
			}
		})
	}
}

func TestPlainComparison(t *testing.T) {
	ref := result{files: map[string][32]byte{"part0": sha256.Sum256([]byte("after"))}}
	s := suite{route: "local", reference: map[string]result{"edit": ref}}
	if err := s.compare("edit", ref); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []result{{}, {exit: 1, files: ref.files}, {diagnostic: "new error", files: ref.files}, {files: map[string][32]byte{"part0": sha256.Sum256([]byte("before"))}}} {
		if err := s.compare("edit", bad); err == nil {
			t.Fatal("accepted different outputs or diagnostics")
		}
	}
}

func TestLibraryEdit(t *testing.T) {
	s := suite{options: options{size: 1, seed: 1}, dir: t.TempDir(), route: "local", keys: map[string]string{}}
	tr := zigcheck.Trace{Actions: map[string]zigcheck.Event{}}
	for name, cmd := range map[string]string{"computed": "build-exe", "part0": "build-exe", "generator": "build-exe", "capp": "build-exe", "consumer": "build-exe", "fixed": "build-lib", "dynamic": "build-lib"} {
		s.keys[name] = "old-" + name
		tr.Actions[name] = zigcheck.Event{Event: "hit", Command: cmd, Key: s.keys[name], Cached: true}
	}
	s.keys["consumer-request"] = "old-request"
	for name, code := range map[string]string{"bin/part0": "93", "bin/capp": "9", "bin/consumer": "16", "bin/computed": "65", "lib/libdynamic.so": "1", "lib/libfixed.a": "1"} {
		if err := write(s.dir, "zig-out/"+name, "#!/bin/sh\nexit "+code+"\n"); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(s.dir, "zig-out", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var checked int
	for _, p := range phases(1, 1, "pkg") {
		switch p.name {
		case "library":
			if !slices.Equal(p.misses, []string{"dynamic", "consumer"}) || p.file != "dynamic.zig" {
				t.Fatal("incorrect library edit")
			}
			tr.Actions["dynamic"] = zigcheck.Event{Event: "local", Command: "build-lib", Key: "edited-library"}
			tr.Actions["consumer"] = zigcheck.Event{Event: "local", Command: "build-exe", Key: "edited-request"}
		case "relinked":
			tr.Actions["dynamic"] = zigcheck.Event{Event: "hit", Command: "build-lib", Key: "edited-library", Cached: true}
			a := zigcheck.Event{Event: "hit", Command: "build-exe", Key: "old-consumer", Cached: true}
			tr.Actions["consumer"] = a
			if err := s.coverage(p, tr); err == nil || !strings.Contains(err.Error(), "old result key") {
				t.Fatalf("did not detect stale shared link: %v", err)
			}
			a.Key = "edited-consumer"
			tr.Actions["consumer"] = a
		case "embed":
			if !slices.Equal(p.misses, []string{"part0", "computed"}) || p.file != "café data.txt" || p.data != "B\n" {
				t.Fatal("incorrect embed edit")
			}
			for name, value := range map[string]string{"part0": "94", "computed": "66"} {
				tr.Actions[name] = zigcheck.Event{Event: "local", Command: "build-exe", Key: "edited-" + name}
				if err := write(s.dir, "zig-out/bin/"+name, "#!/bin/sh\nexit "+value+"\n"); err != nil {
					t.Fatal(err)
				}
			}
		default:
			continue
		}
		if err := s.coverage(p, tr); err != nil {
			t.Fatal(err)
		}
		if _, err := s.outputs(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		checked++
	}
	if checked != 3 {
		t.Fatal("missing library or embed phase")
	}
}

func TestOptions(t *testing.T) {
	for _, args := range [][]string{{"--size=0"}, {"--size=1025"}, {"--jobs=-1"}, {"--local", "--live"}, {"--timeout=0"}, {"unexpected"}} {
		if _, err := parse(args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestMalformedTargets(t *testing.T) {
	for _, target := range targets {
		for _, b := range [][]byte{nil, []byte("not an object"), []byte("\x00asm\x01\x00\x00\x00\x0a\xff"), []byte("\x00asm\x01\x00\x00\x00\x0a\xff\x7f")} {
			if validObject(target.label, b) {
				t.Fatalf("accepted %q for %s", b, target.label)
			}
		}
	}
}
