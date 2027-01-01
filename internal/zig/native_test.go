package zig

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"gust/internal/store"
)

// A private copy of env serves as an ordinary native executable named zig.
// Its "env" and "run" subcommands resolve only to these two fixture scripts.
// The FIFO requires both commands to be alive together without using sleeps.
func nativeFixture(t *testing.T) (exe, cache string) {
	t.Helper()
	root := scratch(t)
	cache = filepath.Join(root, "cache with spaces")
	exe = filepath.Join(root, "zig")
	bin, err := os.ReadFile("/usr/bin/env")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "ready"), 0600); err != nil {
		t.Fatal(err)
	}
	put(t, root, "env", `#!/bin/sh
set -eu
read -r marker < "$ROOT/ready"
test "$marker" = running
printf '    .zig_exe = "%s",\n    .lib_dir = "%s/lib",\n    .global_cache_dir = "%s/global",\n' "$COMPILER" "$ROOT" "$ROOT"
printf '    .version = "%s",\n    .target = "x86_64-linux-musl",\n' "$VERSION"
`)
	put(t, root, "run", `#!/bin/sh
set -eu
test "$1" = "$PWD/native.zig"
test -z "$ZIG_DEBUG_CMD$ZIG_VERBOSE_CMD"
printf 'running\n' > "$ROOT/ready"
printf '%s\n%s\n' "$TRIPLE" "$FEATURES"
`)
	for _, name := range []string{"env", "run"} {
		if err := os.Chmod(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", root)
	t.Setenv("ROOT", root)
	t.Setenv("COMPILER", exe)
	t.Setenv("VERSION", "0.17.1")
	t.Setenv("TRIPLE", "x86_64-linux-musl")
	t.Setenv("FEATURES", "baseline+aes-avx")
	t.Setenv("ZIG_LIB_DIR", "")
	t.Setenv("ZIG_GLOBAL_CACHE_DIR", "")
	t.Setenv("ZIG_DEBUG_CMD", "1")
	t.Setenv("ZIG_VERBOSE_CMD", "1")
	return exe, cache
}

func TestNativeQueryOverlapAndChange(t *testing.T) {
	exe, cache := nativeFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, tc := range []struct{ version, cpu string }{
		{"0.17.1", "baseline+aes-avx"},
		{"0.17.1", "baseline-aes+avx"},
		{"0.16.0", "baseline+aes"},
	} {
		t.Setenv("VERSION", tc.version)
		t.Setenv("FEATURES", tc.cpu)
		got, err := Discover(ctx, exe, cache)
		if err != nil || got.Version != tc.version || got.Target != "x86_64-linux-musl" || got.CPU != tc.cpu {
			t.Fatalf("expected live %s CPU %q, got %+v: %v", tc.version, tc.cpu, got, err)
		}
	}
	t.Setenv("TRIPLE", "aarch64-linux-musl")
	if _, err := Discover(ctx, exe, cache); err == nil || ctx.Err() != nil {
		t.Fatalf("expected mismatched target to fail, got %v (context %v)", err, ctx.Err())
	}
}

func TestNativeQueryRespectsSelectedCompiler(t *testing.T) {
	exe, cache := nativeFixture(t)
	root := filepath.Dir(exe)
	actual := filepath.Join(root, "other")
	put(t, root, "other", `#!/bin/sh
set -eu
test "$1" = run
test "$ZIG_LIB_DIR" = "$ROOT/lib"
test "$ZIG_GLOBAL_CACHE_DIR" = "$ROOT/global"
printf 'x86_64-linux-musl\nbaseline+avx2\n'
`)
	if err := os.Chmod(actual, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPILER", actual)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	got, err := Discover(ctx, exe, cache)
	if err != nil || got.Exe != actual || got.CPU != "baseline+avx2" {
		t.Fatalf("used another executable's target: %+v %v", got, err)
	}
}

func TestNativeQueryRetriesOriginalProbe(t *testing.T) {
	if !compactNative {
		t.Skip("compact query runs only on Linux x86-64")
	}
	exe, cache := nativeFixture(t)
	put(t, filepath.Dir(exe), "run", `#!/bin/sh
set -eu
if test "$#" = 3; then
    printf 'running\n' > "$ROOT/ready"
    test "$2" = -OReleaseSmall && test "$3" = -fno-compiler-rt || exit 0
    echo 'unsupported helper' >&2
    exit 1
fi
test "$#" = 1
test "$1" = "$PWD/native.zig"
test "$ZIG_LIB_DIR" = "$ROOT/lib"
test "$ZIG_GLOBAL_CACHE_DIR" = "$ROOT/global"
printf '%s\n%s\n' "$TRIPLE" "$FEATURES"
`)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	got, err := Discover(ctx, exe, cache)
	if err != nil || got.CPU != os.Getenv("FEATURES") || got.Target != os.Getenv("TRIPLE") {
		t.Fatalf("runtime fallback returned %+v: %v", got, err)
	}
	original, err := os.ReadFile(filepath.Join(cache, "support", store.Sum(nativeSource), "native.zig"))
	if err != nil || !bytes.Equal(original, nativeSource) {
		t.Fatal("did not retry with the original source", err)
	}
}

func TestCompactNativeCPUFeatures(t *testing.T) {
	if !compactNative || os.Getenv("GUST_TEST_ZIG") == "" {
		t.Skip("requires an installed Zig on Linux x86-64")
	}
	tool, err := environment(t.Context(), os.Getenv("GUST_TEST_ZIG"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cache := t.TempDir()
	if _, err := runNative(ctx, tool.Exe, cache, os.Environ(), true).resolve(tool); err != nil {
		t.Fatal("compact probe failed", err)
	}
	t.Run("unwritable report", func(t *testing.T) {
		helper := filepath.Join(cache, "probe")
		cmd := exec.CommandContext(ctx, tool.Exe, "build-exe", "native_linux.zig", "-OReleaseSmall", "-fno-compiler-rt", "-femit-bin="+helper)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build compact probe: %v: %s", err, out)
		}
		readOnly, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer readOnly.Close()
		probe := exec.CommandContext(ctx, helper)
		probe.Stderr = readOnly
		if err := probe.Run(); err == nil || probe.ProcessState == nil || probe.ProcessState.ExitCode() != 1 {
			t.Fatalf("expected probe to fail on a rejected write: %v", err)
		}
	})
	for _, cpu := range []string{"x86_64+aes", "x86_64_v2-sse4_2"} {
		t.Run(cpu, func(t *testing.T) {
			for _, compact := range []bool{true, false} {
				args := []string{"run", "native.zig", "-mcpu=" + cpu}
				if compact {
					args[1] = "native_linux.zig"
					args = append(args, "-OReleaseSmall", "-fno-compiler-rt")
				}
				cmd := exec.CommandContext(ctx, tool.Exe, args...)
				cmd.Env = append(os.Environ(), "ZIG_VERBOSE_CMD=", "ZIG_DEBUG_CMD=")
				out, err := cmd.CombinedOutput()
				if err != nil || string(out) != tool.Target+"\n"+cpu+"\n" {
					t.Fatalf("compact=%v: %v: %q", compact, err, out)
				}
			}
		})
	}
}

func TestNativeQueryPathGuards(t *testing.T) {
	exe, _ := nativeFixture(t)
	if directCompiler("zig") != exe {
		t.Fatal("did not resolve the selected Zig on PATH")
	}
	for _, name := range []string{"ZIG_LIB_DIR", "ZIG_GLOBAL_CACHE_DIR"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "relative path")
			if directCompiler(exe) != "" {
				t.Fatal("relative override used before zig env")
			}
		})
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 3\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if directCompiler(exe) != "" {
		t.Fatal("attempted early query through a launcher script")
	}
}

func TestNativeSourceMaterialization(t *testing.T) {
	cache := scratch(t)
	makeSource := func() (string, error) { return writeSource(cache, "native.zig", nativeSource) }
	path, err := makeSource()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), len(nativeSource)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := makeSource(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, nativeSource) {
		t.Fatal("failed to repair changed probe", err)
	}
	for _, name := range []string{"support", filepath.Join("support", store.Sum(nativeSource)), filepath.Join("support", store.Sum(nativeSource), "native.zig")} {
		t.Run(name, func(t *testing.T) {
			cache, outside := scratch(t), scratch(t)
			dest := filepath.Join(cache, name)
			if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, dest); err != nil {
				t.Fatal(err)
			}
			if _, err := writeSource(cache, "native.zig", nativeSource); err == nil {
				t.Fatal("followed a link")
			}
			if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
				t.Fatal("wrote through a link", err)
			}
		})
	}
}

// Compare against the pre-optimization command, including the exact order and
// spelling of additions and subtractions emitted by the installed compiler.
func TestRealNativeParity(t *testing.T) {
	name := os.Getenv("GUST_TEST_ZIG")
	if name == "" {
		t.Skip("set GUST_TEST_ZIG to compare the installed compiler")
	}
	exe, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	cache := scratch(t)
	want, err := environment(t.Context(), exe)
	if err != nil {
		t.Fatal(err)
	}
	source, err := filepath.Abs("native.zig")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), want.Exe, "run", source)
	cmd.Dir = cache
	cmd.Env = append(os.Environ(), "ZIG_VERBOSE_CMD=", "ZIG_DEBUG_CMD=", "ZIG_LIB_DIR="+want.Lib, "ZIG_GLOBAL_CACHE_DIR="+want.Global)
	reference, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("reference query: %v: %s", err, reference)
	}
	for range 3 {
		got, err := Discover(t.Context(), exe, cache)
		if err != nil {
			t.Fatal(err)
		}
		if data := []byte(got.Target + "\n" + got.CPU + "\n"); !bytes.Equal(data, reference) {
			t.Fatalf("detector returned %q, reference %q", data, reference)
		}
	}
}
