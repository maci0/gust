package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type fixture struct {
	config
	dir, tool, driver, wrapper, cc, cxx string
	env, args, outputs                  []string
	expected                            []string
	reference                           [][32]byte
}

func prepare(c config, tool string) (*fixture, error) {
	parent, err := filepath.Abs(c.work)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(parent, "delegate-")
	if err != nil {
		return nil, err
	}
	f := &fixture{config: c, tool: tool, dir: dir}
	if err := f.setup(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return f, nil
}

func (f *fixture) write(name, content string, mode os.FileMode) error {
	return os.WriteFile(filepath.Join(f.dir, name), []byte(content), mode)
}

func (f *fixture) setup() error {
	for _, sub := range []string{"home", "tmp", "cache", "tools", "src"} {
		if err := os.Mkdir(filepath.Join(f.dir, sub), 0700); err != nil {
			return err
		}
	}
	if err := f.write("ccache.conf", "", 0600); err != nil {
		return err
	}
	path := os.Getenv("PATH")
	if !f.installed {
		path = f.dir + "/tools:" + path
	}
	// Never inherit a project cache configuration, distcc host or a global
	// sccache endpoint. Offline Cargo builds have no dependencies.
	f.env = []string{
		"PATH=" + path, "HOME=" + f.dir + "/home", "TMPDIR=" + f.dir + "/tmp",
		"CARGO_HOME=" + f.dir + "/home/cargo", "CARGO_NET_OFFLINE=true", "CARGO_INCREMENTAL=0",
		"CCACHE_CONFIGPATH=" + f.dir + "/ccache.conf", "CCACHE_DIR=" + f.dir + "/cache",
		"SCCACHE_DIR=" + f.dir + "/cache", "SCCACHE_SERVER_UDS=" + f.dir + "/s.sock", "SCCACHE_IDLE_TIMEOUT=60",
		"LC_ALL=C", "BENCH_UNITS=" + strconv.Itoa(f.units),
	}
	for _, key := range []string{"LD_LIBRARY_PATH", "RUSTUP_HOME"} {
		if value := os.Getenv(key); value != "" {
			f.env = append(f.env, key+"="+value)
		}
	}
	var err error
	if f.tool == "make" || f.installed {
		f.driver, err = exec.LookPath(f.tool)
		if err != nil {
			return err
		}
	} else {
		f.driver = f.dir + "/tools/cargo"
		if err := f.write("tools/cargo", cargoRecorder, 0700); err != nil {
			return err
		}
	}
	cache := "ccache"
	if f.tool == "cargo" {
		cache = "sccache"
	}
	if f.installed {
		f.wrapper, err = exec.LookPath(cache)
		if err != nil {
			return err
		}
	} else {
		f.wrapper = f.dir + "/tools/" + cache
		if err := f.write("tools/"+cache, recorder, 0700); err != nil {
			return err
		}
	}
	if f.tool == "make" {
		return f.makeProject()
	}
	return f.cargoProject()
}

func (f *fixture) makeProject() error {
	var err error
	f.cc, err = exec.LookPath("cc")
	if err != nil {
		return err
	}
	f.cxx, err = exec.LookPath("c++")
	if err != nil {
		return err
	}
	f.args = []string{"-B", fmt.Sprintf("-j%d", f.jobs), "all"}
	var recipes strings.Builder
	for i := 0; i < f.units; i++ {
		cc, src, compiler := "CC", fmt.Sprintf("unit%d.c", i), f.cc
		if i%2 == 1 {
			cc, src, compiler = "CXX", src+"pp", f.cxx
		}
		dst := fmt.Sprintf("unit%d.o", i)
		if err := f.write(src, fmt.Sprintf("int unit%d(void){return %d;}\n", i, i), 0600); err != nil {
			return err
		}
		fmt.Fprintf(&recipes, "%s: %s\n\t@$(%s) -c %s -o %s\n", dst, src, cc, src, dst)
		f.outputs = append(f.outputs, dst)
		f.expected = append(f.expected, fmt.Sprintf("%s\n-c\n%s\n-o\n%s\n", compiler, src, dst))
	}
	return f.write("Makefile", "all: "+strings.Join(f.outputs, " ")+"\n"+recipes.String(), 0600)
}

func (f *fixture) cargoProject() error {
	f.args = []string{"build", "--offline", "--quiet", "--lib"}
	if err := f.write("Cargo.toml", "[package]\nname=\"delegate_fixture\"\nversion=\"0.1.0\"\nedition=\"2021\"\n", 0600); err != nil {
		return err
	}
	if err := f.write("src/lib.rs", "pub fn answer() -> u32 {42}\n", 0600); err != nil {
		return err
	}
	if f.installed {
		f.outputs = []string{"target/debug/libdelegate_fixture.rlib"}
		return nil
	}
	compiler := f.dir + "/tools/rustc"
	if err := f.write("tools/rustc", "#!/bin/sh\nexit 91\n", 0700); err != nil {
		return err
	}
	f.env = append(f.env, "RUSTC="+compiler)
	for i := 0; i < f.units; i++ {
		dst := fmt.Sprintf("unit%d.rlib", i)
		f.outputs = append(f.outputs, dst)
		f.expected = append(f.expected, fmt.Sprintf("%s\n--crate-name\nunit%d\n--crate-type=lib\nsrc/lib.rs\n-o\n%s\n", compiler, i, dst))
	}
	return nil
}

// Each invocation creates exactly one marker containing the complete argv.
// Noclobber rejects duplicate dispatches, even under parallel Make.
const recorder = `#!/bin/sh
set -euC
for output do :; done
printf '%s\n' "$@" > "$output"
`

// The recording driver models a sequence of wrapper execs in one Gust call.
// The installed mode uses an actual offline Cargo build instead.
const cargoRecorder = `#!/bin/sh
set -eu
if [ "$BENCH_UNITS" = 1 ]; then
  exec "$RUSTC_WRAPPER" "$RUSTC" --crate-name unit0 --crate-type=lib src/lib.rs -o unit0.rlib
fi
i=0
while [ "$i" -lt "$BENCH_UNITS" ]; do
  "$RUSTC_WRAPPER" "$RUSTC" --crate-name "unit$i" --crate-type=lib src/lib.rs -o "unit$i.rlib"
  i=$((i+1))
done
`

func (f *fixture) exec(exe string, args, env []string) ([]byte, time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = f.dir
	cmd.Env = append(f.env, env...)
	cmd.WaitDelay = 3 * time.Second
	start := time.Now()
	output, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w\n%s", filepath.Base(exe), err, output)
	}
	return output, elapsed, nil
}

func (f *fixture) start() error {
	if f.installed && f.tool == "cargo" {
		if len(f.dir+"/s.sock") >= 108 {
			return errors.New("choose a shorter --work path for sccache")
		}
		if _, _, err := f.exec(f.wrapper, []string{"--start-server"}, nil); err != nil {
			return err
		}
		st, err := os.Stat(f.dir + "/s.sock")
		if err != nil || st.Mode()&os.ModeSocket == 0 {
			return errors.New("sccache did not bind the private Unix socket")
		}
	}
	return nil
}

func (f *fixture) close() error {
	var stopErr error
	if f.installed && f.tool == "cargo" {
		if _, err := os.Stat(f.dir + "/s.sock"); err == nil {
			_, _, stopErr = f.exec(f.wrapper, []string{"--stop-server"}, nil)
		}
	}
	return errors.Join(stopErr, os.RemoveAll(f.dir))
}

func (f *fixture) command(v int, warm bool) (string, []string, []string) {
	exe, args := f.driver, f.args
	var env []string
	if f.tool == "make" {
		cc, cxx := "cc", "c++"
		if v == 0 {
			cc, cxx = "ccache "+f.cc, "ccache "+f.cxx
		}
		env = append(env, "CC="+cc, "CXX="+cxx)
	} else if v == 0 {
		env = append(env, "RUSTC_WRAPPER="+f.wrapper)
	}
	if v != 0 {
		exe = []string{"", f.baseline, f.candidate}[v]
		args = append([]string{f.tool}, args...)
		if warm {
			env = append(env, "GUST_TRACE=1")
			if f.tool == "cargo" && f.installed {
				// Cargo may capture a successful wrapper's stderr. Its
				// verbose warm-up also records the actual wrapper path.
				args = []string{"cargo", "build", "--offline", "--verbose", "--lib"}
			}
		}
	}
	return exe, args, env
}

func (f *fixture) verifyOutputs() error {
	var fingerprints [][32]byte
	for i, name := range f.outputs {
		b, err := os.ReadFile(filepath.Join(f.dir, name))
		if err != nil {
			return err
		}
		if len(b) == 0 || (!f.installed && !bytes.Equal(b, []byte(f.expected[i]))) {
			return fmt.Errorf("empty output or wrong argument record for %s: %q", name, b)
		}
		h := sha256.Sum256(b)
		if f.reference != nil && f.reference[i] != h {
			return fmt.Errorf("%s differs from the direct build", name)
		}
		fingerprints = append(fingerprints, h)
	}
	if f.reference == nil {
		f.reference = fingerprints
	}
	return nil
}
