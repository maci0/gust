package zig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelativeEnvironment(t *testing.T) {
	root := scratch(t)
	t.Chdir(root)
	exe := filepath.Join(root, "fake-zig")
	put(t, root, "fake-zig", `#!/bin/sh
set -eu
case "$1" in
env)
  printf '    .zig_exe = "%s",\n    .lib_dir = "%s",\n    .global_cache_dir = "%s",\n' "$0" "$ZIG_LIB_DIR" "$ZIG_GLOBAL_CACHE_DIR"
  printf '    .version = "0.17.1",\n    .target = "x86_64-linux-musl",\n' ;;
run)
  test "$ZIG_GLOBAL_CACHE_DIR" = "$EXPECTED_CACHE"
  test "$ZIG_LIB_DIR" = "$EXPECTED_LIB"
  printf 'x86_64-linux-musl\nbaseline\n' ;;
*) exit 1 ;;
esac
`)
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZIG_LIB_DIR", "lib")
	t.Setenv("ZIG_GLOBAL_CACHE_DIR", "./my cache")
	t.Setenv("EXPECTED_LIB", filepath.Join(root, "lib"))
	t.Setenv("EXPECTED_CACHE", filepath.Join(root, "my cache"))
	tool, err := Discover(t.Context(), exe, scratch(t))
	if err != nil || tool.Global != os.Getenv("EXPECTED_CACHE") || tool.Lib != os.Getenv("EXPECTED_LIB") {
		t.Fatalf("unexpected tool %v, %v", tool, err)
	}
	for _, field := range []string{"ZIG_LIB_DIR", "ZIG_GLOBAL_CACHE_DIR"} {
		t.Run(field, func(t *testing.T) {
			t.Setenv(field, "")
			if _, err := environment(t.Context(), exe); err == nil {
				t.Fatalf("empty %s accepted", field)
			}
		})
	}
}

func TestRelativeMaker(t *testing.T) {
	root := scratch(t)
	t.Chdir(root)
	tool := Tool{Exe: "/opt/zig", Lib: filepath.Join(root, "lib"), Global: filepath.Join(root, "my cache")}
	const digest = "0123456789abcdef0123456789abcdef"
	const line = `info: "my cache/o/` + digest + `/maker" build --zig-lib=lib --zig=/opt/zig "--global-cache=my cache" --seed=0x1234 --gust-find-maker`
	maker, seed, err := tool.makerLine(line)
	if err != nil || seed != "0x1234" || maker != filepath.Join(tool.Global, "o", digest, "maker") {
		t.Fatalf("unexpected Maker %q %q: %v", maker, seed, err)
	}
	for _, bad := range []string{
		strings.Replace(line, "my cache/o", "elsewhere/o", 1),
		strings.Replace(line, "--global-cache=my cache", "--global-cache=elsewhere", 1),
		strings.Replace(line, "--zig-lib=lib", "--zig-lib=other", 1),
		strings.Replace(line, "--zig=/opt/zig", "--zig=/other/zig", 1),
		strings.Replace(line, digest, "not-a-digest", 1),
		strings.Replace(line, "0x1234", "1234", 1),
		strings.Replace(line, `"my cache`, "my cache", 1),
	} {
		if _, _, err := tool.makerLine(bad); err == nil {
			t.Errorf("accepted unrelated Maker line %q", bad)
		}
	}
}

func TestRealProjectCachePath(t *testing.T) {
	name := os.Getenv("GUST_TEST_ZIG")
	if name == "" {
		t.Skip("set GUST_TEST_ZIG to exercise Zig")
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		t.Fatal(err)
	}
	root := scratch(t)
	t.Chdir(root)
	want := filepath.Join(root, "global cache")
	for _, override := range []string{"./global cache", want} {
		t.Setenv("ZIG_GLOBAL_CACHE_DIR", override)
		tool, err := environment(t.Context(), exe)
		if err != nil || tool.Global != want {
			t.Fatalf("global cache %q, %v", tool.Global, err)
		}
	}
}
