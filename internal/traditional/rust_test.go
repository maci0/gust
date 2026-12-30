package traditional

import (
	"os"
	"path/filepath"
	"testing"
)

// Observe the actual wrapper chain rather than its installation path. An
// embedded build passes through gust-rustc, while a Go-only build invokes
// sccache directly. Both must hand the compiler the same command.
func rustFixture(t *testing.T) *fixture {
	t.Helper()
	f := setup(t)
	f.toolchain("ccache", "distcc", "rustc")
	f.script("sccache", `
test "${CARGO_INCREMENTAL-}" != 1 || exit 90
test "${1##*/}" = rustc || exit 91
test -z "${GUST_INTERNAL_TRAD_RUST-}" || exit 92
printf 'sccache[%s] ' "${SCCACHE_IGNORE_SERVER_IO_ERROR-unset}"
exec "$@"`)
	// Cargo runs even its -vV probe through outer, then workspace, then
	// rustc. A forced [env] entry applies after Gust has configured Cargo.
	f.script("cargo", `
if [ "${FORCE_INCREMENTAL-}" = 1 ]; then export CARGO_INCREMENTAL=1; fi
printf 'incremental[%s,%s] ' "${CARGO_INCREMENTAL-unset}" "${CARGO_BUILD_INCREMENTAL-unset}"
inner=${RUSTC_WORKSPACE_WRAPPER-${CARGO_BUILD_RUSTC_WORKSPACE_WRAPPER-}}
outer=${RUSTC_WRAPPER-${CARGO_BUILD_RUSTC_WRAPPER-}}
set -- rustc -vV
if [ -n "$inner" ]; then set -- "$inner" "$@"; fi
if [ -n "$outer" ]; then set -- "$outer" "$@"; fi
exec "$@"`)
	return f
}

func TestRustcSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		env    []string
		prefix string
	}{
		{"automatic", nil, "sccache[1] "},
		{"C-tools-ignored", []string{"DISTCC_HOSTS=localhost", "CCACHE_PREFIX=distcc"}, "sccache[1] "},
		{"explicit-sccache-setting", []string{"SCCACHE_IGNORE_SERVER_IO_ERROR=0"}, "sccache[0] "},
		{"incremental", []string{"CARGO_INCREMENTAL=1"}, ""},
		{"local", []string{"LOCAL=1"}, ""},
		{"no-cache", []string{"BYPASS=1"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := rustFixture(t)
			f.env = append(f.env, tc.env...)
			out, diag := f.run(0, "rustc", "--crate-name", "sample", "src/a b.rs", "--cfg", `name="a $b"`, "")
			want := tc.prefix + "rustc <--crate-name> <sample> <src/a b.rs> <--cfg> <name=\"a $b\"> <>\n"
			if out != want || diag != "" {
				t.Fatalf("want %q, got %q, stderr %q", want, out, diag)
			}
		})
	}
}

func TestRustcWithoutSccache(t *testing.T) {
	f := setup(t)
	f.toolchain("rustc", "ccache", "distcc")
	f.env = append(f.env, "DISTCC_HOSTS=localhost")
	out, diag := f.run(0, "rustc", "-vV")
	if out != "rustc <-vV>\n" || diag != "" {
		t.Fatalf("unexpected Rust probe %q, stderr %q", out, diag)
	}
}

func TestRustcExistingWrapperAlias(t *testing.T) {
	f := setup(t)
	f.script("sccache", `printf '%s %s\n' "${0##*/}" "$1"`)
	if err := os.Symlink("sccache", filepath.Join(f.bin, "rustc")); err != nil {
		t.Fatal(err)
	}
	out, diag := f.run(0, "rustc", "-vV")
	if out != "rustc -vV\n" || diag != "" {
		t.Fatalf("compiler alias wrapped again: %q, stderr %q", out, diag)
	}
}

func TestRustcErrorStatusAndStreams(t *testing.T) {
	f := rustFixture(t)
	f.script("rustc", `
IFS= read -r input
printf '%s\n' "$input"
printf 'rustc diagnostic\n' >&2
exit 77`)
	out, diag := f.run(77, "rustc", "-", "--print=file-names")
	if out != "sccache[1] input from parent\n" || diag != "rustc diagnostic\n" {
		t.Fatalf("lost compiler output: stdout %q stderr %q", out, diag)
	}
}

func TestCargoRustcProbe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		env    []string
		prefix string
	}{
		{"development-default", nil, "incremental[0,unset] sccache[1] "},
		{"incremental-on", []string{"CARGO_INCREMENTAL=1"}, "incremental[1,unset] "},
		{"incremental-off", []string{"CARGO_INCREMENTAL=0"}, "incremental[0,unset] sccache[1] "},
		{"build-incremental-on", []string{"CARGO_BUILD_INCREMENTAL=true"}, "incremental[unset,true] sccache[1] "},
		{"build-incremental-off", []string{"CARGO_BUILD_INCREMENTAL=false"}, "incremental[unset,false] sccache[1] "},
		{"forced-config", []string{"CARGO_INCREMENTAL=0", "FORCE_INCREMENTAL=1"}, "incremental[1,unset] "},
		{"local", []string{"LOCAL=1"}, "incremental[unset,unset] "},
		{"no-cache", []string{"BYPASS=1"}, "incremental[unset,unset] "},
		{"empty-override", []string{"RUSTC_WRAPPER="}, "incremental[unset,unset] "},
		{"workspace", []string{"RUSTC_WORKSPACE_WRAPPER=inner"}, "incremental[unset,unset] inner "},
		{"both-wrappers", []string{"RUSTC_WRAPPER=outer", "RUSTC_WORKSPACE_WRAPPER=inner"}, "incremental[unset,unset] outer inner "},
		{"configured-wrappers", []string{"CARGO_BUILD_RUSTC_WRAPPER=outer", "CARGO_BUILD_RUSTC_WORKSPACE_WRAPPER=inner"}, "incremental[unset,unset] outer inner "},
		{"explicit-despite-local", []string{"LOCAL=1", "RUSTC_WRAPPER=outer"}, "incremental[unset,unset] outer "},
		{"explicit-despite-bypass", []string{"BYPASS=1", "RUSTC_WORKSPACE_WRAPPER=inner"}, "incremental[unset,unset] inner "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := rustFixture(t)
			f.script("outer", `printf 'outer '; exec "$@"`)
			f.script("inner", `printf 'inner '; exec "$@"`)
			f.env = append(f.env, tc.env...)
			if tc.name == "forced-config" {
				dir := filepath.Join(f.dir, ".cargo")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				body := []byte("[env]\nCARGO_INCREMENTAL = { value = \"1\", force = true }\n")
				if err := os.WriteFile(filepath.Join(dir, "config.toml"), body, 0600); err != nil {
					t.Fatal(err)
				}
			}
			out, diag := f.run(0, "cargo", "build", "--offline")
			want := tc.prefix + "rustc <-vV>\n"
			if out != want || diag != "" {
				t.Fatalf("want %q, got %q, stderr %q", want, out, diag)
			}
		})
	}
}
