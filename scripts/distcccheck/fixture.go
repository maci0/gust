package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gust/internal/fleet"
)

// The same compiler fronts the local preprocessor, local control build and
// remote code generator. No instructions from a returned object are run.
const compiler = `#!/bin/sh
set -eu
if [ -n "${GUST_TEST_CONTACTS:-}" ]; then printf '%s\n' "${0##*/}" >> "$GUST_TEST_CONTACTS"; fi
case "${0##*/}" in
    clang)   exec "$GUST_TEST_ZIG" cc "$@" ;;
    clang++) exec "$GUST_TEST_ZIG" c++ "$@" ;;
    *) exit 2 ;;
esac
`

const server = `#!/bin/sh
set -eu
test "$#" = 2 && test "$1" = --inetd && test "$2" = --enable-tcp-insecure || exit 64
d=${0%/*}
export PATH="$d/tools:/usr/bin:/bin"
export LD_LIBRARY_PATH="$d/lib"
export GUST_TEST_CONTACTS="$d/calls"
export GUST_TEST_ZIG="$(cat "$d/zig-path")"
export DISTCC_CMDLIST="$d/compilers"
export TMPDIR="$d/tmp" ZIG_GLOBAL_CACHE_DIR="$d/cache"
unset DISPLAY WAYLAND_DISPLAY WAYLAND_SOCKET XAUTHORITY DBUS_SESSION_BUS_ADDRESS
exec "$d/backend" "$@" --verbose --log-file "$d/daemon.log"
`

const fakeSortie = `#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$2" = gust-local && test "$3" = -- || exit 64
exec /bin/sh -c "$4"
`

func readELF(name string) ([]byte, error) {
	st, err := os.Stat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 {
		return nil, errors.New("expected a small regular distccd or libpopt ELF file")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil || f.Machine != elf.EM_X86_64 || (f.Type != elf.ET_DYN && f.Type != elf.ET_EXEC) {
		return nil, errors.New("expected Linux x86-64 programs")
	}
	if bytes.Contains(data, []byte("/home/")) || bytes.Contains(data, []byte("/Users/")) {
		return nil, errors.New("refusing to bundle a file with home directory paths")
	}
	return data, nil
}

func bundle(distccd, popt string) ([]byte, error) {
	files := map[string][]byte{"distccd": []byte(server), "tools/clang": []byte(compiler), "tools/clang++": []byte(compiler)}
	var err error
	if files["backend"], err = readELF(distccd); err != nil {
		return nil, err
	}
	if popt != "" {
		if filepath.Base(popt) != "libpopt.so.0" {
			return nil, errors.New("expected an explicit libpopt.so.0")
		}
		if files["lib/libpopt.so.0"], err = readELF(popt); err != nil {
			return nil, err
		}
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	t := tar.NewWriter(z)
	for _, name := range names {
		b := files[name]
		if err := t.WriteHeader(&tar.Header{Name: name, Size: int64(len(b)), Mode: 0700}); err != nil {
			return nil, err
		}
		if _, err := t.Write(b); err != nil {
			return nil, err
		}
	}
	if err := t.Close(); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type trial struct {
	config                       fleet.Config
	host, dir, remote, gust, zig string
	live                         bool
}

func (t trial) remoteRun(ctx context.Context, script string, input []byte) (string, error) {
	cmd, err := t.config.Exec(ctx, t.host, script)
	if err != nil {
		return "", err
	}
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("worker setup or observation: %w: %.512s", err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func (t trial) setup(ctx context.Context, payload []byte, digest string) error {
	zig := `"$HOME/.cache/gust/worker/tools/0.17.1/zig"`
	if !t.live {
		// The offline stand-in can use a local toolchain with spaces.
		zig = "'" + strings.ReplaceAll(t.zig, "'", "'\\''") + "'"
	}
	setup := fmt.Sprintf(`set -eu
umask 077
d=%s
mkdir "$d"
trap "rm -r \"$d\"" EXIT
cd "$d"
mkdir tools lib tmp
cat > fixture.gz
echo "%x  fixture.gz" | sha256sum -c - >/dev/null
tar xzf fixture.gz
zig=%s
test -x "$zig" || zig=$(command -v zig)
echo "%s  $zig" | sha256sum -c - >/dev/null
echo "$zig" > zig-path
printf "%%s\n" "$d/tools/clang" "$d/tools/clang++" > compilers
LD_LIBRARY_PATH="$d/lib" ./backend --version >/dev/null
: > calls
trap - EXIT`, t.remote, sha256.Sum256(payload), zig, digest)
	_, err := t.remoteRun(ctx, setup, payload)
	return err
}

func (t trial) cleanup() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := t.remoteRun(ctx, "rm -r -- "+t.remote, nil)
	return err
}
