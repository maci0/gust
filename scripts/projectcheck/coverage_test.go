package main

import (
	"crypto/sha256"
	"io"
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
		{"wrong-reason", func(tr *zigcheck.Trace) { tr.Passes[0].Reason = "unrelated" }},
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
			tr := zigcheck.Trace{Actions: map[string]zigcheck.Event{}, Passes: []zigcheck.Event{{Name: "computed", Reason: computed}}}
			for name, cmd := range map[string]string{"generator": "build-exe", "capp": "build-exe", "consumer": "build-exe", "fixed": "build-lib", "dynamic": "build-lib"} {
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
