package app

import (
	"os"
	"path/filepath"
	"testing"

	"gust/internal/fleet"
)

func TestCargoCompilerEnrollment(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GUST_CONFIG", filepath.Join(dir, "workers.json"))
	t.Setenv("GUST_KEEPALIVE", "off")
	t.Setenv("GUST_WORKERS", "")
	t.Setenv("GUST_RUSTC", "")
	t.Setenv("CARGO_HOME", filepath.Join(dir, "cargo-home"))
	t.Setenv("PATH", dir)
	for _, name := range []string{"RUSTC", "CARGO_BUILD_RUSTC", "RUSTUP_TOOLCHAIN"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, content string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	saved := write("saved-rustc", "#!/bin/sh\nexit 0\n", 0700)
	override := write("override-rustc", "#!/bin/sh\nexit 0\n", 0700)
	bad := write("not-executable", "", 0600)
	missing := filepath.Join(dir, "missing-rustc")
	write("cargo", "#!/bin/sh\nprintf '%s' \"$RUSTC\" > selected\n", 0700)
	workersCommand := func(wantError bool, args ...string) {
		t.Helper()
		p, err := parse(append([]string{"workers"}, args...))
		if err == nil {
			_, err = workers(t.Context(), options{}, p)
		}
		if (err != nil) != wantError {
			t.Fatalf("workers %v: %v, want error %v", args, err, wantError)
		}
	}
	enrolled := func(want string) {
		t.Helper()
		c, err := fleet.Load("", "")
		if err != nil || c.Rustc != want {
			t.Fatalf("saved compiler %q, want %q: %v", c.Rustc, want, err)
		}
	}
	cargo := func(opts options, wantCode int, wantCompiler string) {
		t.Helper()
		if code := runCargo(t.Context(), opts, []string{"build"}); code != wantCode {
			t.Fatalf("cargo exited %d, want %d", code, wantCode)
		}
		if wantCode == 0 {
			selected, err := os.ReadFile("selected")
			if err != nil || string(selected) != wantCompiler {
				t.Fatalf("Cargo selected %q, want %q: %v", selected, wantCompiler, err)
			}
		}
	}
	local := options{local: true}

	workersCommand(false, "set", "--rustc="+saved, "gust-fixture")
	for _, invalid := range []string{"", "rustc", missing, bad} {
		workersCommand(true, "set", "--rustc="+invalid, "gust-fixture")
		enrolled(saved)
	}
	cargo(local, 0, saved)
	cargo(options{bypass: true}, 0, saved)
	cargo(options{names: "off"}, 0, saved)
	t.Setenv("GUST_RUSTC", override)
	enrolled(saved)
	cargo(local, 0, override)
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_RUSTC", "")
	cargo(local, 2, "")
	t.Setenv("GUST_RUSTC", bad)
	cargo(local, 2, "")
	if err := os.Mkdir(".cargo", 0700); err != nil {
		t.Fatal(err)
	}
	config := write(".cargo/config.toml", "[build]\nrustc = 'chosen-in-config'\n", 0600)
	cargo(local, 0, "")
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUSTC", "chosen-by-cargo")
	cargo(local, 0, "chosen-by-cargo")

	workersCommand(false, "set", "gust-fixture")
	enrolled("")
	workersCommand(false, "set", "--rustc="+override, "gust-fixture")
	enrolled(override)
	workersCommand(false, "clear")
	enrolled("")
}
