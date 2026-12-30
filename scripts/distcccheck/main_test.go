package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gust/internal/fleet"
)

func TestOfflineTransportScope(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "sortie")
	if err := os.WriteFile(fake, []byte(fakeSortie), 0700); err != nil {
		t.Fatal(err)
	}
	config := fleet.Config{Sortie: fake, Workers: []string{"gust-local", "gust-other"}}
	for _, name := range config.Workers {
		tr := trial{config: config, host: name}
		got, err := tr.remoteRun(t.Context(), "cat", []byte("marker"))
		if name == "gust-local" && (err != nil || got != "marker") || name != "gust-local" && err == nil {
			t.Fatalf("unexpected route %q, %q, %v", name, got, err)
		}
	}
}

func TestIsolatedEnvironment(t *testing.T) {
	const bad = "never-inherit"
	for _, key := range []string{"GUST_VIA", "GUST_WORKERS", "DISTCC_HOSTS", "DISTCC_SSH", "DISTCC_FALLBACK", "CCACHE_DIR", "CCACHE_PREFIX", "CCACHE_REMOTE_STORAGE", "CFLAGS", "SSH_ASKPASS", "GUST_TEST_CONTACTS"} {
		t.Setenv(key, bad)
	}
	dir := t.TempDir()
	tr := trial{dir: dir, zig: "/private/zig", remote: "/tmp/gust-distcc-fixture"}
	cmd := tr.command(t.Context(), "/bin/true")
	if strings.Contains(strings.Join(cmd.Env, "\n"), bad) {
		t.Fatal("leaked a user build or route override")
	}
	for _, v := range []string{"GUST_DISTCC=sortie", "DISTCC_FALLBACK=0", "DISTCC_SKIP_LOCAL_RETRY=1", "GUST_CONFIG=" + dir + "/workers.json", "CCACHE_DIR=" + dir + "/ccache"} {
		if !slices.Contains(cmd.Env, v) {
			t.Errorf("missing %q", v)
		}
	}
}

func TestBundleBoundaries(t *testing.T) {
	if _, err := bundle(t.TempDir(), ""); err == nil {
		t.Fatal("accepted directory as server")
	}
	tmp := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(tmp, []byte("plain text"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle(tmp, ""); err == nil {
		t.Fatal("accepted invalid server")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("test fixture requires Linux x86-64")
	}
	if _, err := bundle("/bin/true", "/bin/ls"); err == nil {
		t.Fatal("accepted an arbitrary library name")
	}
	first, err := bundle("/bin/true", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := bundle("/bin/true", "")
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("unstable archive: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	r := tar.NewReader(gz)
	var names []string
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Mode != 0700 || h.Typeflag != tar.TypeReg || h.Uname != "" || h.Gname != "" {
			t.Fatal("unexpected archive metadata")
		}
		names = append(names, h.Name)
	}
	if !slices.Equal(names, []string{"backend", "distccd", "tools/clang", "tools/clang++"}) {
		t.Fatalf("unexpected archive entries %q", names)
	}
}
