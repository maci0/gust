package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GUST_INTERNAL_DEPTH", "40")
	t.Setenv("PATH", dir)
	if got, ok := runTool(t.Context(), options{}, "emerge", nil); got != 126 || !ok {
		t.Fatalf("recursive command: %v %d", ok, got)
	}
	t.Setenv("GUST_INTERNAL_DEPTH", "")
	if got := runPortage(t.Context(), options{}, nil); got != 127 {
		t.Fatalf("missing tool: %d", got)
	}
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	exe := filepath.Join(dir, "emerge")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 17\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := runPortage(t.Context(), options{}, nil); got != 126 {
		t.Fatalf("relative search path: %d", got)
	}
	t.Setenv("PATH", dir)
	t.Setenv("GUST_PORTAGE", "ccache")
	t.Setenv("FEATURES", "sandbox test")
	for _, key := range []string{"CCACHE_DISABLE", "CCACHE_PREFIX", "CCACHE_PREFIX_CPP", "DISTCC_HOSTS"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	if _, reason := portageEnv(options{}); reason != "ccache unavailable" {
		t.Fatal(reason)
	}
	if err := os.Link(exe, filepath.Join(dir, "ccache")); err != nil {
		t.Fatal(err)
	}
	if got := runPortage(t.Context(), options{}, nil); got != 17 {
		t.Fatalf("lost status: %d", got)
	}
	if _, reason := portageEnv(options{local: true}); !strings.Contains(reason, "controls") {
		t.Fatal(reason)
	}
	t.Setenv("FEATURES", "-ccache")
	if _, reason := portageEnv(options{}); !strings.Contains(reason, "FEATURES") {
		t.Fatal(reason)
	}
	t.Setenv("CCACHE_PREFIX", "")
	if _, reason := portageEnv(options{}); !strings.Contains(reason, "CCACHE_PREFIX") {
		t.Fatal(reason)
	}
}

func TestPortageChild(t *testing.T) {
	f := newShellFixture(t)
	f.tool("ccache", "exit 75")
	f.tool("emerge", `test -z "${GUST_PORTAGE+x}${GUST_INTERNAL_TRAD_DIR-}${GUST_INTERNAL_CPP_SOCKET-}"
printf '%s\n' "$FEATURES" "$USE" "$CFLAGS" "$@"
echo "ebuild diagnostic" >&2
exit 31`)
	for _, tc := range []struct{ features, setting, want string }{
		{"sandbox", "", "sandbox ccache"},
		{"sandbox -ccache", "", "sandbox -ccache"},
		{"sandbox ccache", "", "sandbox ccache"},
		{"sandbox distcc", "", "sandbox distcc"},
		{"sandbox icecream", "", "sandbox icecream"},
		{"-* sandbox", "", "-* sandbox"},
		{"sandbox", "CCACHE_DISABLE=", "sandbox"},
		{"sandbox", "GUST_PORTAGE=off", "sandbox"},
		{"sandbox", "--local", "sandbox"},
		{"sandbox", "--no-cache", "sandbox"},
	} {
		args := []string{"--trace=json"}
		original := f.env
		f.env = append(f.env, "GUST_PORTAGE=ccache", "FEATURES="+tc.features, "USE=extra -ssl", "CFLAGS=-O2 -pipe")
		if strings.HasPrefix(tc.setting, "--") {
			args = append(args, tc.setting)
		} else if tc.setting != "" {
			f.env = append(f.env, tc.setting)
		}
		out, diag := f.run(31, append(args, "emerge", "--buildpkgonly", "app-misc/test")...)
		f.env = original
		if out != tc.want+"\nextra -ssl\n-O2 -pipe\n--buildpkgonly\napp-misc/test\n" ||
			!strings.Contains(diag, `"command":"emerge"`) || !strings.HasSuffix(diag, "ebuild diagnostic\n") {
			t.Errorf("%+v: %q %q", tc, out, diag)
		}
	}
}
