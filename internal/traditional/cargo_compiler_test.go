package traditional

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCargoJobs(t *testing.T) {
	for _, tt := range []struct {
		env, args string
		want      int
	}{
		{"", "build", 8},
		{"", "build -j 32", 32},
		{"", "build -j32", 32},
		{"", "build --jobs 32", 32},
		{"", "build --jobs=32", 32},
		{"16", "build", 16},
		{"16", "build -j 2", 2},
		{"16", "build -j default", 8},
		{"", "build -j -2", 6},
		{"", "build -j -20", 1},
		{"", "build -j", 8},
		{"", "run -- -j 32", 8},
	} {
		t.Setenv("CARGO_BUILD_JOBS", tt.env)
		if got := CargoJobs(strings.Fields(tt.args), 8); got != tt.want {
			t.Errorf("CARGO_BUILD_JOBS=%q cargo %s: %d jobs, want %d", tt.env, tt.args, got, tt.want)
		}
	}
}

func TestCargoCompilerChoices(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CARGO_HOME", filepath.Join(dir, "cargo-home"))
	for _, name := range []string{"RUSTC", "CARGO_BUILD_RUSTC", "RUSTUP_TOOLCHAIN"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "explicit")
			if CargoAllowsRustc([]string{"build"}) {
				t.Fatal("Gust would override the environment")
			}
		})
	}
	for _, args := range [][]string{
		{"+stable", "build"},
		{"build", "--config", "build.rustc='configured'"},
		{"build", "--config=other.toml"},
		{"-C", "elsewhere", "build"},
	} {
		if CargoAllowsRustc(args) {
			t.Errorf("Gust would override the compiler for %v", args)
		}
	}
	if !CargoAllowsRustc([]string{"run", "--", "--config=program-arg"}) {
		t.Error("program arguments after -- must be ignored")
	}
	if err := os.Mkdir(".cargo", 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		config string
		allow  bool
	}{
		{"[build]\nrustc = \"configured\"\n", false},
		{"build . 'rustc' = \"configured\"\n", false},
		{"build = { rustc = 'configured' }\n", false},
		{"[env]\nRUSTC = { value = 'configured', force = true }\n", false},
		{"include = ['other.toml']\n", false},
		{"build.\"ru\\u0073tc\" = 'configured'\n", false},
		{"[build]\nrustc-wrapper = 'configured'\n", true},
	} {
		if err := os.WriteFile(".cargo/config.toml", []byte(tt.config), 0600); err != nil {
			t.Fatal(err)
		}
		if got := CargoAllowsRustc([]string{"build"}); got != tt.allow {
			t.Errorf("CargoAllowsRustc with %q = %v, want %v", tt.config, got, tt.allow)
		}
	}
}
