package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gust/internal/store"
)

func (c workerCheck) checkNativeLink() error {
	dir := filepath.Join(c.root, "native")
	manifest := "[package]\nname='native_fixture'\nversion='0.1.0'\nedition='2021'\n" +
		"[dependencies]\nnative_macro={path='macro'}\n" +
		"[profile.release]\nlto='thin'\ncodegen-units=1\nstrip=true\n"
	source := `
#[link(name = "m")]
unsafe extern "C" { fn sin(value: f64) -> f64; }
fn main() {
    let address = std::hint::black_box(sin as unsafe extern "C" fn(f64) -> f64);
    println!("{} {} {}", unsafe { address(0.0) }, native_macro::text!(), env!("BUILD_RAN_HERE"));
}
`
	build := `
fn main() {
    let location = std::env::var("FIXTURE_BUILD_SCRIPT_CLIENT").unwrap();
    println!("cargo:rustc-env=BUILD_RAN_HERE={}", location);
}
`
	macroManifest := "[package]\nname='native_macro'\nversion='0.1.0'\nedition='2021'\n[lib]\nproc-macro=true\n"
	macro := `
#[proc_macro]
pub fn text(_: proc_macro::TokenStream) -> proc_macro::TokenStream {
    "\"worker macro\"".parse().unwrap()
}
`
	for name, data := range map[string]string{
		"Cargo.toml": manifest, "src/main.rs": source, "build.rs": build,
		"macro/Cargo.toml": macroManifest, "macro/src/lib.rs": macro,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			return err
		}
	}
	target := filepath.Join(c.root, "native-target")
	env := append(c.processEnv("native-target"), "FIXTURE_BUILD_SCRIPT_CLIENT=coordinator")
	args := []string{"build", "--release", "--offline", "-j", "2"}
	ref := exec.CommandContext(c.ctx, c.cargo, args...)
	ref.Dir, ref.Env = dir, env
	if out, err := ref.CombinedOutput(); err != nil {
		return fmt.Errorf("direct Rust link: %w\n%s", err, out)
	}
	expected, err := nativeArtifacts(target)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	run := exec.CommandContext(c.ctx, c.gust, append([]string{"--trace=json", "cargo"}, args...)...)
	run.Dir = dir
	run.Env = append(env, "GUST_ROUTE=remote", "GUST_KEEPALIVE=off",
		"GUST_RUST_HERMETIC_PACKAGES=native_fixture",
		"GUST_CACHE_DIR="+filepath.Join(c.root, "native-cache"))
	out, err := run.CombinedOutput()
	if err != nil {
		return fmt.Errorf("worker Rust link: %w\n%s", err, out)
	}
	want := map[string]bool{"native_fixture": true, "native_macro": true, "build_script_build": true}
	for line := range strings.SplitSeq(string(out), "\n") {
		var event struct {
			compilerEvent
			ToolSent     *int64 `json:"tool_sent_bytes"`
			WireReceived int64  `json:"wire_received_bytes"`
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.Event != "remote" || !want[event.Name] {
			continue
		}
		if event.ToolSent == nil || *event.ToolSent != 0 || event.WireReceived == 0 {
			return errors.New("native link did not reuse the worker runtime or record its wire bytes")
		}
		delete(want, event.Name)
	}
	if len(want) != 0 {
		return fmt.Errorf("missing native worker links %v\n%s", want, out)
	}
	actual, err := nativeArtifacts(target)
	if err != nil {
		return err
	}
	if !slices.Equal(expected, actual) {
		return errors.New("worker-linked artifacts differ from direct links")
	}
	return nil
}

func nativeArtifacts(target string) ([]store.File, error) {
	var files []store.File
	err := filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		name := entry.Name()
		if name != "native_fixture" && !(strings.HasPrefix(name, "libnative_macro-") && strings.HasSuffix(name, ".so")) &&
			!(strings.HasPrefix(name, "build_script_build") && filepath.Ext(name) == "") {
			return nil
		}
		rel, err := filepath.Rel(target, path)
		if err != nil {
			return err
		}
		file, err := store.Describe(path, rel)
		if err != nil {
			return err
		}
		files = append(files, file)
		return nil
	})
	if err == nil && len(files) < 3 {
		err = errors.New("missing native fixture artifacts")
	}
	return files, err
}
