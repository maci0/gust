package linker

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettings(t *testing.T) {
	for _, setting := range []string{"", "default", "auto", "mold", "lld", "wild", "/bin/ld"} {
		t.Setenv("GUST_LINKER", setting)
		if (Validate(setting) != nil) != (setting == "/bin/ld") || Enabled() != (setting != "" && setting != "default") {
			t.Fatal(setting)
		}
	}
	var b bytes.Buffer
	Options{TraceJSON: true, TraceWriter: &b}.Report("/usr/bin/gcc", "lld", "selected")
	if b.String() != "{\"command\":\"gcc\",\"event\":\"linker\",\"name\":\"lld\",\"reason\":\"selected\"}\n" {
		t.Fatal(b.String())
	}
	b.Reset()
	Options{Trace: true, TraceWriter: &b}.Report("gcc", "default", "explicit")
	if b.String() != "gust: linker    gcc default   explicit\n" {
		t.Fatal(b.String())
	}
	Options{}.Report("gcc", "default", "explicit")
}

func TestProbe(t *testing.T) {
	if runtime.GOOS != "linux" || host == 0 {
		t.Skip("requires native Linux")
	}
	t.Setenv("GUST_CACHE_DIR", t.TempDir())
	for _, tool := range []string{"gcc", "g++", "clang", "clang++"} {
		driver, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		if _, err := driverKind(t.Context(), driver); err != nil {
			t.Log(tool, err)
			continue
		}
		for _, name := range Candidates {
			t.Run(tool+"-"+name, func(t *testing.T) {
				flag, err := Probe(t.Context(), driver, name)
				if err != nil {
					t.Skip(err)
				}
				if strings.HasPrefix(tool, "clang") {
					if !strings.HasPrefix(flag, "--ld-path=/") {
						t.Fatal(flag)
					}
				} else if flag != "-fuse-ld="+name {
					t.Fatal(flag)
				}
				if next, err := Probe(t.Context(), driver, name); err != nil || next != flag {
					t.Fatal(next, err)
				}
				// A broken temporary directory is invisible to the cached
				// build path. Doctor must still try a fresh probe.
				t.Setenv("TMPDIR", driver)
				if err := Check(t.Context(), driver, name); err == nil {
					t.Fatal("doctor reused a saved successful probe")
				}
			})
		}
	}
}

func TestRejectInvalidProbe(t *testing.T) {
	if err := Check(t.Context(), "gcc", "lld"); err != errDriver {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := Probe(ctx, "gcc", "lld"); err != errDriver {
		t.Fatal(err)
	}
	if _, err := probe(ctx, "/missing", "unknown", false, true); err == nil {
		t.Fatal("accepted unknown linker")
	}
	if native(t.TempDir()) || hasBanner("lld\n/usr/bin/lld -v\nGNU ld 1.0", "lld") {
		t.Fatal("false positive")
	}
	file := filepath.Join(t.TempDir(), "gcc")
	if err := os.WriteFile(file, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := driverKind(ctx, file); err != errDriver {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if driver, err := exec.LookPath("gcc"); err == nil {
		if _, err := driverKind(ctx, driver); err != errDriver {
			t.Fatal(err)
		}
	}
	if probeMarker(file, "missing") != "" {
		t.Fatal("cached missing file")
	}
	t.Setenv("GUST_CACHE_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if probeMarker(file, file) != "" {
		t.Fatal("cached without user directory")
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := probe(ctx, file, "wild", false, true); err == nil {
		t.Fatal("missing linker")
	}
}

func TestProbeIsolation(t *testing.T) {
	if runtime.GOOS != "linux" || host == 0 {
		t.Skip("native Linux")
	}
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	target := "Target: " + arch + "-linux-gnu\n"
	for _, info := range []string{target + "unknown version", target + "clang version 18\nConfiguration file: x", target + "gcc version 14\nReading specs from x", "Target: " + arch + "-windows-gnu\ngcc version 14"} {
		if _, err := identifyDriver(info, nil); err != errDriver {
			t.Fatal(info, err)
		}
	}
	dir := t.TempDir()
	t.Setenv("GUST_CACHE_DIR", dir)
	t.Setenv("PATH", dir)
	if err := os.Symlink("/bin/false", filepath.Join(dir, "ld.lld")); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(dir, "driver")
	if err := os.WriteFile(driver, []byte("#!/bin/sh\n/bin/cp /bin/false \"$7\"\necho LLD 1.0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := probe(t.Context(), driver, "lld", false, true); err == nil || !strings.Contains(err.Error(), "run probe failed") {
		t.Fatal(err)
	}
	if _, err := probe(t.Context(), "/bin/true", "lld", false, true); err == nil || !strings.Contains(err.Error(), "link probe failed") {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", driver)
	if _, err := probe(t.Context(), driver, "lld", false, true); err == nil {
		t.Fatal("missing probe scratch directory")
	}
}

func TestProbeMarker(t *testing.T) {
	t.Setenv("GUST_CACHE_DIR", t.TempDir())
	driver := filepath.Join(t.TempDir(), "cc")
	if err := os.WriteFile(driver, nil, 0700); err != nil {
		t.Fatal(err)
	}
	key := probeMarker(driver, driver)
	if err := os.WriteFile(driver, []byte("new"), 0700); err != nil {
		t.Fatal(err)
	}
	second := probeMarker(driver, driver)
	t.Setenv("LIBRARY_PATH", "alternate")
	if key == "" || key == second || second == probeMarker(driver, driver) {
		t.Fatal("stale probe")
	}
}
