package worker

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gust/internal/c3compile"
	"gust/internal/store"
)

func TestC3Protocol(t *testing.T) {
	h := C3Hello()
	if c3Rejection(h, os.ErrNotExist) == "" {
		t.Fatal("accepted missing isolation")
	}
	h.Version = "unknown"
	var wire bytes.Buffer
	if err := Serve(t.Context(), testStore(t), bytes.NewReader(packet(t, h)), &wire); err != nil {
		t.Fatal(err)
	}
	if err := NewConn(&wire, io.Discard).Start(h); err == nil {
		t.Fatal("incompatible compiler")
	}
	if err := Serve(t.Context(), testStore(t), bytes.NewReader(packet(t, C3Hello())), brokenWriter{}); err == nil {
		t.Fatal("broken greeting")
	}
	for _, reply := range [][]byte{nil, packet(t, answer{Hit: true})} {
		if _, err := NewConn(bytes.NewReader(reply), io.Discard).SubmitC3(testStore(t), ".", "c3c", c3compile.Plan{}); err == nil {
			t.Fatal("bad C3 setup")
		}
	}
}

type c3Disconnect struct{ count int }

func (w *c3Disconnect) Write(b []byte) (int, error) {
	w.count++
	if w.count > 1 {
		return 0, io.ErrClosedPipe
	}
	return len(b), nil
}

func TestC3Worker(t *testing.T) {
	exe, err := exec.LookPath("c3c")
	if err != nil {
		t.Skip("requires static C3 release")
	}
	f, err := store.Describe(exe, "c3c")
	if err != nil || f != c3compile.Compiler() {
		t.Skip("requires static C3 release")
	}
	if err := exec.Command("/usr/bin/bwrap", "--unshare-all", "--ro-bind", "/", "/", "--", "/bin/true").Run(); err != nil {
		t.Skip("Bubblewrap namespaces unavailable")
	}
	dir := t.TempDir()
	client, server := testStore(t), testStore(t)
	if err := server.Import(f, exe); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		s   *store.Store
		out io.Writer
	}{
		{testStore(t), io.Discard}, {server, &c3Disconnect{}}, {server, io.Discard},
	} {
		if err := Serve(t.Context(), tc.s, bytes.NewReader(packet(t, C3Hello())), tc.out); err == nil {
			t.Fatal("ignored truncated setup")
		}
	}
	a := c3compile.Action{Args: strings.Fields("compile-only test.c3 --use-stdlib=no -g0 --threads 1 --x86cpu=baseline --linux-libc=gnu --emit-only test"), Epoch: "42"}
	a.Files = []store.File{artifact("test.c3", "missing")}
	p, err := a.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Compile(t.Context(), server, nil); err == nil {
		t.Fatal("missing staged source")
	}
	for _, source := range []string{"module test; fn int main() => 7;", "module test; fn int main() => 7;", "invalid C3", "$$TIME"} {
		if err := os.WriteFile(filepath.Join(dir, "test.c3"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		a.Files = []store.File{artifact("test.c3", source)}
		p, err := a.Validate()
		if err != nil {
			t.Fatal(err)
		}
		out, err := pair(t, server, C3Hello()).SubmitC3(client, dir, exe, p)
		if strings.HasPrefix(source, "module") {
			if err != nil || p.Check(out.Result) != nil || out.ToolSent != 0 {
				t.Fatalf("worker: %+v %v", out, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
	a.Args = []string{"run"}
	if _, err := pair(t, server, C3Hello()).SubmitC3(client, dir, exe, c3compile.Plan{Action: a}); err == nil {
		t.Fatal("invalid C3 request")
	}
}
