package worker

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gust/internal/store"
	"gust/internal/zig"
)

func TestBadHandshake(t *testing.T) {
	for _, h := range []Hello{
		{Protocol: Protocol + 1, Version: "0.17.1", ToolID: store.Sum(nil)},
		{Protocol: Protocol, Version: "0.17.1", ToolID: "../invalid"},
		{Protocol: Protocol, Version: "../../bad", ToolID: store.Sum(nil)},
	} {
		var result bytes.Buffer
		if err := Serve(t.Context(), testStore(t), bytes.NewReader(packet(t, h)), &result); err != nil {
			t.Fatal(err)
		}
		var ready Ready
		if err := NewConn(&result, nil).recv(&ready); err != nil || ready.Error == "" || ready.ToolID != "" {
			t.Fatalf("bad handshake: %+v %v", ready, err)
		}
	}
	h := Hello{Protocol: Protocol, Version: "0.17.1", ToolID: store.Sum(nil)}
	for _, ready := range []Ready{{ToolID: "wrong"}, {Error: "failed", ToolID: h.ToolID}} {
		if err := NewConn(bytes.NewReader(packet(t, ready)), io.Discard).Start(h); err == nil {
			t.Fatalf("accepted mismatched worker %+v", ready)
		}
	}
}

func clearToolEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ZIG_LIBC", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "LIBRARY_PATH", "NIX_CFLAGS_COMPILE", "NIX_CFLAGS_LINK", "NIX_LDFLAGS", "ZIG_LOCAL_CACHE_DIR", "SOURCE_DATE_EPOCH"} {
		t.Setenv(name, "") // Restore the caller's value after the test.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func pair(t *testing.T, server *store.Store, h Hello) *Conn {
	t.Helper()
	left, right := net.Pipe()
	deadline := time.Now().Add(30 * time.Second)
	if err := left.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if err := right.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	done := make(chan error, 1)
	go func() {
		defer right.Close()
		done <- Serve(ctx, server, right, right)
	}()
	t.Cleanup(func() {
		_ = left.Close()
		defer cancel()
		if err := <-done; err != nil {
			t.Errorf("worker failed at shutdown: %v", err)
		}
	})
	conn := NewConn(left, left)
	if err := conn.Start(h); err != nil {
		t.Fatal(err)
	}
	return conn
}

// Supply a closed local toolchain fixture. Loading a real compiler or contacting
// a download service is never required by the transport tests.
func fakeTool(t *testing.T, s *store.Store) (Hello, string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	clearToolEnv(t)
	h := Hello{Protocol: Protocol, Version: "0.17.1"}
	base := filepath.Join(s.Dir, "tools", h.Version)
	lib := filepath.Join(base, "lib")
	if err := os.MkdirAll(lib, 0700); err != nil {
		t.Fatal(err)
	}
	const compiler = `#!/bin/sh
set -eu
if test "$1" = version; then echo 0.17.1; exit 0; fi
test "$1" = build-obj
while test "$1" != --cache-dir; do shift; done
out="$2/o/00000000000000000000000000000000"
mkdir -p "$out"
cat >/dev/null
printf 'object' > "$out/unit.o"
printf 'x' >> "${0%/*}/compiled"
cat "${0%/*}/reply"
`
	exe := filepath.Join(base, "zig")
	if err := os.WriteFile(exe, []byte(compiler), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "reply"), zigReply(h.Version, "\x05main.zig"), 0600); err != nil {
		t.Fatal(err)
	}
	tool := zig.Tool{Exe: exe, Lib: lib, Version: h.Version}
	id, err := tool.Fingerprint(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.ToolID = id
	return h, filepath.Join(base, "compiled")
}

func TestWorkerCacheRecovery(t *testing.T) {
	client, server := testStore(t), testStore(t)
	h, log := fakeTool(t, server)
	conn := pair(t, server, h)
	p := plan(t)
	p.ToolID = h.ToolID
	object := artifact("unit.o", "object")
	submit := func(hit bool, sent int64, count int) {
		t.Helper()
		out, err := conn.Submit(client, p)
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		if out.Cached != hit || out.Sent != sent || out.Received != object.Size || len(out.Result.Files) != 1 || out.Result.Files[0] != object {
			t.Fatalf("unexpected compile: hit=%v sent=%d received=%d outputs=%v", out.Cached, out.Sent, out.Received, out.Result.Files)
		}
		recorded, err := os.ReadFile(log)
		if err != nil || len(recorded) != count {
			t.Fatalf("expected %d compiler calls, got %q: %v", count, recorded, err)
		}
	}
	submit(false, 6, 1)
	submit(true, 0, 1)

	// A fully framed rejection must leave the next request usable.
	bad := p
	bad.Args = []string{"build-obj", "main.zig", "-fincremental"}
	if _, err := conn.Submit(client, bad); !errors.Is(err, ErrAction) {
		t.Fatalf("expected compile rejection: %v", err)
	}
	submit(true, 0, 1)

	// Equal lengths defeat a stat-only test. The first following request
	// should recompile or refetch, without shipping bad data to the client.
	if err := os.WriteFile(server.Blob(object.Hash), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	submit(false, 0, 2)
	submit(true, 0, 2)
	if err := os.WriteFile(server.Blob(p.Files[0].Hash), []byte("stale!"), 0600); err != nil {
		t.Fatal(err)
	}
	p.Args = append(p.Args, "-Odebug")
	submit(false, 6, 3)
	submit(true, 0, 3)
	// A perfectly checksummed record can still be unsuitable for an action.
	if err := server.Save(p.Key(), store.Result{Reply: zigReply(p.Version, "\x05other.zig"), Files: []store.File{object}}); err != nil {
		t.Fatal(err)
	}
	submit(false, 0, 4)
}

func TestLargeSource(t *testing.T) {
	data := strings.Repeat("text", 1<<19)
	raw := artifact("embed.bin", data)
	s := testStore(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, raw.Path), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var wire bytes.Buffer
	c := NewConn(nil, &wire)
	if err := c.upload(s, root, raw); err != nil {
		t.Fatal(err)
	}
	if err := c.out.Flush(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(s.Dir, "tmp"))
	if err != nil || len(files) != 0 || s.Has(raw) {
		t.Fatalf("client retained upload: %v %v", files, err)
	}
	if err := NewConn(&wire, nil).readFile(testStore(t), raw); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerRealCompiler(t *testing.T) {
	exe := os.Getenv("GUST_TEST_ZIG")
	if exe == "" {
		t.Skip("set GUST_TEST_ZIG for a real worker")
	}
	clearToolEnv(t)
	client, server := testStore(t), testStore(t)
	resolved, err := exec.LookPath(exe)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		t.Fatal(err)
	}
	tool, err := zig.Discover(t.Context(), resolved, client.Dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tool.Fingerprint(client.Dir)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]string{
		"main.zig":                           `const v = @import("opts"); export fn count() usize { return v.value.len; }`,
		".zig-cache/o/generator/options.zig": `pub const value = @embedFile("data.txt");`,
		".zig-cache/o/generator/data.txt":    "gust",
	}
	for path, data := range fixtures {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// The exact host compiler is the only program on PATH. This test cannot
	// fetch anything, even if there is a version or fingerprint mismatch.
	bin := t.TempDir()
	if err := os.Symlink(tool.Exe, filepath.Join(bin, "zig")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	h := Hello{Protocol: Protocol, Version: tool.Version, ToolID: id}
	c := pair(t, server, h)
	args := []string{"build-obj", "--dep", "opts", "-Mroot=main.zig", "-Mopts=.zig-cache/o/generator/options.zig", "--name", "unit", "--listen=-"}
	p, err := zig.PlanCompile(tool, id, dir, args, true)
	if err != nil {
		t.Fatal(err)
	}
	cold, err := c.Submit(client, p)
	if err != nil {
		t.Fatal(err)
	}
	warm, err := c.Submit(testStore(t), p)
	if err != nil {
		t.Fatal(err)
	}
	if cold.Cached || !warm.Cached || warm.Sent != 0 || cold.Sent == 0 || warm.Received == 0 || !bytes.Equal(cold.Result.Reply, warm.Result.Reply) {
		t.Fatal("invalid replay")
	}
	// Changing targets must fetch a new object but reuse staged inputs.
	// Inspect the ELF header without executing the cross-target artifact.
	crossArgs := []string{"build-obj", "-target", "aarch64-linux-musl", "--dep", "opts", "-Mroot=main.zig",
		"-target", "aarch64-linux-musl", "-Mopts=.zig-cache/o/generator/options.zig", "--name", "unit", "--listen=-"}
	cross, err := zig.PlanCompile(tool, id, dir, crossArgs, true)
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.Submit(client, cross)
	if err != nil {
		t.Fatal(err)
	}
	if result.Cached || result.Sent != 0 {
		t.Fatalf("target change reused a native object or resent %d bytes", result.Sent)
	}
	file, err := cross.Primary(result.Result.Files)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := elf.Open(client.Blob(file.Hash))
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Close()
	if obj.Type != elf.ET_REL || obj.Machine != elf.EM_AARCH64 {
		t.Fatalf("wrong object: %v %v", obj.Type, obj.Machine)
	}
}

func TestWorkerSourceDateEpoch(t *testing.T) {
	client, server := testStore(t), testStore(t)
	h, _ := fakeTool(t, server)
	// Replace the fake compiler with one that records SOURCE_DATE_EPOCH and TZ
	// inside the produced object file so we prove exact env isolation.
	const compiler = `#!/bin/sh
set -eu
if test "$1" = version; then echo 0.17.1; exit 0; fi
test "$1" = build-obj
while test "$1" != --cache-dir; do shift; done
out="$2/o/00000000000000000000000000000000"
mkdir -p "$out"
cat >/dev/null
printf 'sde=%s;tz=%s' "${SOURCE_DATE_EPOCH-<unset>}" "${TZ-<unset>}" > "$out/unit.o"
cat "${0%/*}/reply"
`
	base := filepath.Join(server.Dir, "tools", h.Version)
	exe := filepath.Join(base, "zig")
	if err := os.WriteFile(exe, []byte(compiler), 0700); err != nil {
		t.Fatal(err)
	}
	tool := zig.Tool{Exe: exe, Lib: filepath.Join(base, "lib"), Version: h.Version}
	id, err := tool.Fingerprint(server.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.ToolID = id
	// Set a decoy environment on the worker host.
	t.Setenv("SOURCE_DATE_EPOCH", "9999")
	t.Setenv("TZ", "Pacific/Auckland")
	conn := pair(t, server, h)

	submit := func(epoch string, wantHit bool, wantBody string) {
		t.Helper()
		p := plan(t)
		p.ToolID = h.ToolID
		p.SourceDateEpoch = epoch
		out, err := conn.Submit(client, p)
		if err != nil {
			t.Fatalf("epoch=%q: %v", epoch, err)
		}
		if out.Cached != wantHit {
			t.Fatalf("epoch=%q: cached=%v, want %v", epoch, out.Cached, wantHit)
		}
		got, err := os.ReadFile(client.Blob(out.Result.Files[0].Hash))
		if err != nil || string(got) != wantBody {
			t.Fatalf("epoch=%q: object=%q, want %q (%v)", epoch, got, wantBody, err)
		}
	}

	submit("", false, "sde=<unset>;tz=UTC")
	submit("1000", false, "sde=1000;tz=UTC")
	submit("2000", false, "sde=2000;tz=UTC")
	submit("1000", true, "sde=1000;tz=UTC")

	bad := plan(t)
	bad.ToolID = h.ToolID
	bad.SourceDateEpoch = "not-a-number"
	if _, err := conn.Submit(client, bad); !errors.Is(err, ErrAction) {
		t.Fatalf("expected ErrAction for malformed SOURCE_DATE_EPOCH, got %v", err)
	}
	// Connection must remain healthy after rejecting a bad request.
	submit("2000", true, "sde=2000;tz=UTC")
}

func TestWorkerDeltaAndExactDedupWireReduction(t *testing.T) {
	client, server := testStore(t), testStore(t)
	h, _ := fakeTool(t, server)

	// Generate a 2 MiB incompressible-ish binary artifact, then emit a slightly
	// edited version on the second compile so we prove >99% wire byte reduction
	// end-to-end across Serve <-> Submit.
	baseDir := t.TempDir()
	art1 := make([]byte, 2<<20)
	var state uint64 = 0x123456789abcdef0
	for i := range art1 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		art1[i] = byte(state)
	}
	art2 := bytes.Clone(art1)
	copy(art2[100_000:], []byte("edited-symbol-payload"))
	art1Path := filepath.Join(baseDir, "art1.o")
	art2Path := filepath.Join(baseDir, "art2.o")
	if err := os.WriteFile(art1Path, art1, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(art2Path, art2, 0600); err != nil {
		t.Fatal(err)
	}

	compiler := `#!/bin/sh
set -eu
if test "$1" = version; then echo 0.17.1; exit 0; fi
test "$1" = build-obj
while test "$1" != --cache-dir; do shift; done
out="$2/o/00000000000000000000000000000000"
mkdir -p "$out"
cat >/dev/null
if grep -q v2 main.zig; then
  cp "` + art2Path + `" "$out/unit.o"
else
  cp "` + art1Path + `" "$out/unit.o"
fi
cat "${0%/*}/reply"
`
	base := filepath.Join(server.Dir, "tools", h.Version)
	exe := filepath.Join(base, "zig")
	if err := os.WriteFile(exe, []byte(compiler), 0700); err != nil {
		t.Fatal(err)
	}
	tool := zig.Tool{Exe: exe, Lib: filepath.Join(base, "lib"), Version: h.Version}
	id, err := tool.Fingerprint(server.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.ToolID = id
	conn := pair(t, server, h)

	// Compile v1: cold transfer of 2 MiB artifact.
	p1 := plan(t)
	p1.ToolID = h.ToolID
	out1, err := conn.Submit(client, p1)
	if err != nil {
		t.Fatalf("v1 submit: %v", err)
	}
	got1, err := os.ReadFile(client.Blob(out1.Result.Files[0].Hash))
	if err != nil || !bytes.Equal(got1, art1) {
		t.Fatalf("v1 output mismatch: %v", err)
	}

	// Re-submit v1 (different flag that produces the exact same output blob):
	// client ALREADY has the exact output blob -> 0 blob bytes over wire!
	p1Dup := p1
	p1Dup.Args = append(slices.Clone(p1.Args), "-Odebug")
	outDup, err := conn.Submit(client, p1Dup)
	if err != nil {
		t.Fatalf("dup submit: %v", err)
	}
	if outDup.WireReceived == 0 || outDup.WireReceived >= 2048 {
		t.Fatalf("exact output blob dedup failed: WireReceived=%d for %d-byte blob", outDup.WireReceived, len(art1))
	}

	// Compile v2: 1-line edit -> worker uses v1 as delta base -> >99% reduction!
	p2 := plan(t)
	p2.ToolID = h.ToolID
	if err := os.WriteFile(filepath.Join(p2.Dir, "main.zig"), []byte("source v2"), 0600); err != nil {
		t.Fatal(err)
	}
	p2.Files = []store.File{artifact("main.zig", "source v2")}
	out2, err := conn.Submit(client, p2)
	if err != nil {
		t.Fatalf("v2 submit: %v", err)
	}
	got2, err := os.ReadFile(client.Blob(out2.Result.Files[0].Hash))
	if err != nil || !bytes.Equal(got2, art2) {
		t.Fatalf("v2 output mismatch: %v", err)
	}
	if out2.WireSent == 0 || out2.WireReceived == 0 || out2.WireReceived > int64(len(art2))/100 {
		t.Fatalf("expected >99%% wire reduction on delta edit: WireSent=%d WireReceived=%d, raw=%d (v1 WireReceived=%d)", out2.WireSent, out2.WireReceived, len(art2), out1.WireReceived)
	}
}

func TestLargeReplyDeltaAndInvalidRejection(t *testing.T) {
	client, server := testStore(t), testStore(t)
	h, _ := fakeTool(t, server)

	// Build two large (>10 KiB) Zig replies simulating hundreds of stdlib paths
	// where only the output digest differs.
	var inputs []string
	inputs = append(inputs, "\x05main.zig")
	for i := range 400 {
		inputs = append(inputs, "\x02std/module_"+strings.Repeat("x", 16)+string(rune('a'+(i%26)))+string(rune('0'+(i/26)))+".zig")
	}
	reply1 := zigReply(h.Version, inputs...)
	reply2 := bytes.Clone(reply1)
	// Flip one byte in the 16-byte digest inside tag 2 so the reply hash changes.
	reply2[len(reply2)-18] ^= 0x55
	badReply := zigReply(h.Version, append(slices.Clone(inputs), "\x05undeclared.zig")...)

	base := filepath.Join(server.Dir, "tools", h.Version)
	if err := os.WriteFile(filepath.Join(base, "reply1"), reply1, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "reply2"), reply2, 0600); err != nil {
		t.Fatal(err)
	}
	const compiler = `#!/bin/sh
set -eu
if test "$1" = version; then echo 0.17.1; exit 0; fi
test "$1" = build-obj
while test "$1" != --cache-dir; do shift; done
cat >/dev/null
if grep -q v2 main.zig; then
  out="$2/o/00000000000000000000000000005500"
  mkdir -p "$out"
  printf 'object' > "$out/unit.o"
  cat "${0%/*}/reply2"
else
  out="$2/o/00000000000000000000000000000000"
  mkdir -p "$out"
  printf 'object' > "$out/unit.o"
  cat "${0%/*}/reply1"
fi
`
	exe := filepath.Join(base, "zig")
	if err := os.WriteFile(exe, []byte(compiler), 0700); err != nil {
		t.Fatal(err)
	}
	tool := zig.Tool{Exe: exe, Lib: filepath.Join(base, "lib"), Version: h.Version}
	id, err := tool.Fingerprint(server.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.ToolID = id
	conn := pair(t, server, h)

	p1 := plan(t)
	p1.ToolID = h.ToolID
	out1, err := conn.Submit(client, p1)
	if err != nil || !bytes.Equal(out1.Result.Reply, reply1) {
		t.Fatalf("large reply 1 failed: %v", err)
	}

	p2 := plan(t)
	p2.ToolID = h.ToolID
	if err := os.WriteFile(filepath.Join(p2.Dir, "main.zig"), []byte("source v2"), 0600); err != nil {
		t.Fatal(err)
	}
	p2.Files = []store.File{artifact("main.zig", "source v2")}
	out2, err := conn.Submit(client, p2)
	if err != nil || !bytes.Equal(out2.Result.Reply, reply2) {
		t.Fatalf("large reply 2 failed: %v", err)
	}
	// Reply 2 (~12 KiB) must delta-compress against reply 1 to a few hundred bytes.
	if out2.WireReceived >= int64(len(reply2))/10 {
		t.Fatalf("expected large reply delta compression: WireReceived=%d for %d-byte reply", out2.WireReceived, len(reply2))
	}

	// An invalid large reply sent over the wire must be rejected BEFORE any
	// output file blob is read or persisted in the client store.
	badClient := testStore(t)
	outFile := artifact("unit.o", "never-store-me")
	wf, err := toWireFiles([]store.File{outFile})
	if err != nil {
		t.Fatal(err)
	}
	ans := wireAnswer{
		Hit:       true,
		ReplyHash: rawHash(t, store.Sum(badReply)),
		ReplySize: int64(len(badReply)),
		Files:     wf,
	}
	wire := bytes.Join([][]byte{
		packet(t, ans),
		wireBlobFlate(t, string(badReply)),
		wireBlobFlate(t, "never-store-me"),
	}, nil)
	if _, err := NewConn(bytes.NewReader(wire), io.Discard).Submit(badClient, p1); err == nil || badClient.Has(outFile) {
		t.Fatalf("invalid large reply accepted or leaked output blob: err=%v has=%v", err, badClient.Has(outFile))
	}
}
