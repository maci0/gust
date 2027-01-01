package traditional

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildFrontend(t *testing.T) {
	for _, name := range []string{"./configure", "../src/configure", "/src/configure", "autoreconf", "meson", "scons", "bitbake"} {
		if !BuildFrontend(name) {
			t.Error(name)
		}
	}
	for _, name := range []string{"configure", "./configure.ac", "./meson", "other"} {
		if BuildFrontend(name) {
			t.Error(name)
		}
	}
	for _, tc := range []struct {
		tool, args string
		jobs       int
	}{
		{"meson", "compile", 6}, {"meson", "compile -j 3 -C build", 3},
		{"scons", "", 1}, {"scons", "-j2", 2}, {"scons", "--jobs=8", 8}, {"scons", "-j", math.MaxInt},
	} {
		if jobs, ok := BuildJobs(tc.tool, strings.Fields(tc.args), 4); !ok || jobs != tc.jobs {
			t.Errorf("%s %s jobs %d, build %t", tc.tool, tc.args, jobs, ok)
		}
	}
}

func TestMesonReady(t *testing.T) {
	f := setup(t)
	t.Chdir(f.dir)
	t.Setenv("NINJA", "")
	t.Setenv("PATH", f.bin)
	f.toolchain("meson")
	for _, args := range []string{"-C", "-Cmissing", "reconfigure", "--ninja-args=reconfigure", "--clean"} {
		if MesonReady(t.Context(), strings.Fields(args)) {
			t.Errorf("unsafe options %s", args)
		}
	}
	if err := os.WriteFile(filepath.Join(f.tmp, "build.ninja"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-j2", "-C", f.tmp}
	if MesonReady(t.Context(), args) {
		t.Error("missing Ninja")
	}
	f.script("ninja", `echo 'Regenerating build files'`)
	if MesonReady(t.Context(), args) {
		t.Error("pending regeneration")
	}
	f.script("ninja", `test -f build.ninja; test "$*" = "-n build.ninja"; echo 'ninja: no work to do.'`)
	if !MesonReady(t.Context(), args) || !MesonReady(t.Context(), []string{"-C" + f.tmp, "target"}) {
		t.Error("current manifest")
	}
	t.Setenv("NINJA", "custom")
	if MesonReady(t.Context(), args) {
		t.Error("custom Ninja")
	}
}

func TestSiteSelection(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("SCONSFLAGS", "")
	for _, args := range []string{"-j2", "--directory src", "-Csrc -Q", "--directory=src --jobs=2", "target CC=mycc"} {
		if !defaultSite(strings.Fields(args), "linux") {
			t.Errorf("unexpected delegation for %s", args)
		}
	}
	for _, args := range []string{"-C", "-C src -C again", "--directory=", "--site-dir=local", "--no-site-dir", "-u", "-D", "-U", "--search-up", "--foo"} {
		if DelegateReason("scons", strings.Fields(args)) == "" {
			t.Errorf("changed site for %s", args)
		}
	}
	for _, dir := range []string{"src", ".scons", "Library/Application Support/SCons"} {
		if err := os.MkdirAll(filepath.Join(dir, "site_scons"), 0700); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(dir, "Library") && defaultSite([]string{"-C", dir}, "linux") {
			t.Errorf("ignored %s site", dir)
		}
	}
	if defaultSite(nil, "darwin") || defaultSite(nil, "linux") {
		t.Error("ignored user site")
	}
	t.Setenv("SCONSFLAGS", "--no-site-dir")
	if defaultSite(nil, "linux") {
		t.Error("ignored SCONSFLAGS")
	}
}

func TestFrontendRoutes(t *testing.T) {
	f := setup(t)
	f.toolchain("cc", "ccache")
	f.script("meson", `printf '%s ' "$*"; cc -c 'two words.c'`)
	for _, action := range []string{"setup", "install", "compile"} {
		want := action + " -C two words "
		if action == "compile" {
			want += "ccache[unset] "
		}
		if got, _ := f.run(0, "meson", action, "-C", "two words"); got != want+"cc <-c> <two words.c>\n" {
			t.Fatal(got)
		}
	}
	f.run(127, "./configure")
	f.script("bitbake", `cc -c recipe.c`)
	if got, _ := f.run(0, "bitbake"); got != "cc <-c> <recipe.c>\n" {
		t.Fatal(got)
	}
	f.script("scons", `case "$1" in
--site-dir=*) test -r "${1#*=}/site_init.py"; printf 'site '; shift ;;
esac
printf '%s ' "$*"
cc -c unit.c`)
	for _, env := range [][]string{nil, {"TEST_CPP_LAUNCHER=/worker"}} {
		original := f.env
		f.env = append(f.env, env...)
		if got, _ := f.run(0, "scons", "-j2", "NAME=two words"); got != "site -j2 NAME=two words cc <-c> <unit.c>\n" {
			t.Fatal(got)
		}
		f.env = original
	}
	for _, setting := range []string{"BYPASS=1", "TMPDIR=/dev/null", "CCACHE_DISABLE=1", "SCONSFLAGS=--no-site-dir"} {
		original := f.env
		f.env = append(f.env, setting)
		if got, _ := f.run(0, "scons", "-j2"); got != "-j2 cc <-c> <unit.c>\n" {
			t.Errorf("%s: %s", setting, got)
		}
		f.env = original
	}
}
