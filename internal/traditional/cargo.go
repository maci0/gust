package traditional

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

func selectRust(o Options) compiler {
	// sccache rejects even version probes when Cargo enables incremental compilation.
	if o.Local || os.Getenv("CARGO_INCREMENTAL") == "1" {
		return compiler{}
	}
	return compiler{program: optional("sccache"), label: "sccache", settings: serverFallback()}
}

// CargoLocalCache keeps Cargo's usual sccache path when available.
func CargoLocalCache(o Options) bool {
	return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" &&
		os.Getenv("CARGO_INCREMENTAL") != "1" && selectRust(o).program == "" &&
		(o.CargoRustc != "" || os.Getenv("RUSTC") != "" || os.Getenv("CARGO_BUILD_RUSTC") != "" || optional("rustc") != "")
}

func configureCargo(cmd *exec.Cmd, args []string, o Options) {
	if o.CargoWrapper != "" && !cargoSettings(args).wrapper {
		path := o.CargoWrapper
		if shim := o.launcher("gust-rustc"); shim != "" {
			compiler{program: path}.route(cmd, "RUST", o)
			path = shim
		}
		cmd.Env = append(cmd.Env, "RUSTC_WRAPPER="+path, "GUST_INTERNAL_RUST_SOCKET="+o.CargoSocket)
		o.trace("cargo", "direct Rust coordinator")
		return
	}
	c := selectRust(o)
	if c.program == "" {
		o.trace("cargo", "no automatic sccache")
		return
	}
	settings := cargoSettings(args)
	if settings.wrapper {
		o.trace("cargo", "preserved explicit Cargo settings")
		return
	}
	label := "RUSTC_WRAPPER=sccache"
	if path := o.launcher("gust-rustc"); path != "" {
		c.route(cmd, "RUST", o)
		cmd.Env = append(cmd.Env, "RUSTC_WRAPPER="+path)
		label = "sccache via Zig shim"
	} else {
		cmd.Env = append(cmd.Env, "RUSTC_WRAPPER="+c.program)
		cmd.Env = append(cmd.Env, c.settings...)
	}
	// Incremental rustc cannot use sccache; override dev default only when unset by user.
	if !settings.incremental {
		cmd.Env = append(cmd.Env, "CARGO_INCREMENTAL=0")
		label += " CARGO_INCREMENTAL=0"
	}
	o.trace("cargo", label)
}

type cargoConfig struct{ wrapper, incremental, rustc bool }

// Match a compiler key in an ordinary or dotted assignment, an inline
// table, or a table heading. Ambiguous config syntax defers to Cargo.
var cargoRustcKey = regexp.MustCompile(`(^|[.{,\[])[ \t]*["']?rustc["']?[ \t]*[=.\]]`)

func CargoAllowsWrapper(args []string) bool {
	return !cargoSettings(args).wrapper
}

func CargoAllowsRustc(args []string) bool {
	if len(args) > 0 && strings.HasPrefix(args[0], "+") {
		return false
	}
	for _, name := range []string{"RUSTC", "CARGO_BUILD_RUSTC", "RUSTUP_TOOLCHAIN"} {
		if _, set := os.LookupEnv(name); set {
			return false
		}
	}
	return !cargoSettings(args).rustc
}

// CargoJobs resolves Cargo concurrency from args, env, and CPUs (ignores build.jobs in TOML).
func CargoJobs(args []string, cpus int) int {
	setting := os.Getenv("CARGO_BUILD_JOBS")
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "-j" || arg == "--jobs" {
			if i+1 < len(args) {
				setting = args[i+1]
			}
		} else if value, ok := strings.CutPrefix(arg, "--jobs="); ok {
			setting = value
		} else if value, ok := strings.CutPrefix(arg, "-j"); ok {
			setting = strings.TrimPrefix(value, "=")
		}
	}
	n, err := strconv.Atoi(setting)
	switch {
	case err != nil || n == 0:
		return cpus // "default", or a mistake that Cargo reports itself
	case n < 0:
		return max(1, cpus+n)
	}
	return n
}

func cargoSettings(args []string) cargoConfig {
	var c cargoConfig
	for _, name := range []string{"RUSTC_WRAPPER", "RUSTC_WORKSPACE_WRAPPER", "CARGO_BUILD_RUSTC_WRAPPER", "CARGO_BUILD_RUSTC_WORKSPACE_WRAPPER"} {
		// An empty RUSTC_WRAPPER explicitly disables wrapping.
		if _, set := os.LookupEnv(name); set {
			c.wrapper = true
		}
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "CARGO_INCREMENTAL" || name == "CARGO_BUILD_INCREMENTAL" || strings.HasPrefix(name, "CARGO_PROFILE_") && strings.HasSuffix(name, "_INCREMENTAL") {
			c.incremental = true
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return cargoConfig{wrapper: true, rustc: true}
	}
	manifest := filepath.Join(dir, "Cargo.toml")
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--config" || strings.HasPrefix(arg, "--config=") || strings.HasPrefix(arg, "-C") {
			return cargoConfig{wrapper: true, rustc: true}
		}
		if arg == "--manifest-path" && i+1 < len(args) {
			i++
			manifest = args[i]
		}
		if value, ok := strings.CutPrefix(arg, "--manifest-path="); ok {
			manifest = value
		}
	}

	// --manifest-path may select a workspace profile outside the current directory.
	for {
		c.readConfig(filepath.Join(dir, ".cargo"))
		if parent := filepath.Dir(dir); parent == dir {
			break
		} else {
			dir = parent
		}
	}
	home := os.Getenv("CARGO_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return cargoConfig{wrapper: true, rustc: true}
		}
		home = filepath.Join(user, ".cargo")
	}
	c.readConfig(home)
	manifest, err = filepath.Abs(manifest)
	if err != nil {
		c.incremental = true
	}
	for !c.incremental && !c.wrapper {
		c.inspect(manifest, true)
		dir = filepath.Dir(manifest)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		manifest = filepath.Join(parent, "Cargo.toml")
	}
	return c
}

func (c *cargoConfig) readConfig(dir string) {
	for _, name := range []string{"config", "config.toml"} {
		c.inspect(filepath.Join(dir, name), false)
	}
}

// Detect declarations rather than interpreting TOML or executing Cargo.
// Ambiguous config includes and unreadable files defer to Cargo.
func (c *cargoConfig) inspect(path string, manifest bool) {
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return
	}
	if err == nil && st.Mode().IsRegular() && st.Size() <= 1<<20 {
		if data, err := os.ReadFile(path); err == nil {
			for line := range strings.SplitSeq(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				line = strings.ReplaceAll(strings.ToLower(line), "_", "-")
				key, _, _ := strings.Cut(line, "=")
				key = strings.Trim(key, " \t\"'")
				if !manifest && (key == "include" || cargoRustcKey.MatchString(line) || key == "cargo-build-rustc" || strings.Contains(line, `\`)) {
					c.rustc = true
				}
				if !manifest && (key == "include" || strings.Contains(line, "cargo-incremental") || strings.Contains(line, "rustc-wrapper") || strings.Contains(line, "rustc-workspace-wrapper")) {
					c.wrapper = true
				}
				if strings.Contains(line, "incremental") || manifest && key == "workspace" {
					c.incremental = true
				}
			}
			return
		}
	}
	if !manifest {
		c.wrapper, c.rustc = true, true
	}
	c.incremental = true
}
