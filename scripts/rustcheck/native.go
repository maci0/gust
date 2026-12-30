package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func (c workerCheck) checkNativeLink() error {
	dir := filepath.Join(c.root, "native")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0700); err != nil {
		return err
	}
	manifest := "[package]\nname='native_fixture'\nversion='0.1.0'\nedition='2021'\n" +
		"[profile.release]\nlto='thin'\ncodegen-units=1\nstrip=true\n"
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(manifest), 0600); err != nil {
		return err
	}
	source := `
#[link(name = "m")]
unsafe extern "C" { fn sin(value: f64) -> f64; }
fn main() {
    let address = std::hint::black_box(sin as unsafe extern "C" fn(f64) -> f64);
    println!("{}", unsafe { address(0.0) });
}
`
	if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte(source), 0600); err != nil {
		return err
	}
	target := filepath.Join(c.root, "native-target")
	path := filepath.Join(target, "release", "native_fixture")
	args := []string{"build", "--release", "--offline", "-j", "2"}
	ref := exec.CommandContext(c.ctx, c.cargo, args...)
	ref.Dir, ref.Env = dir, c.processEnv("native-target")
	if out, err := ref.CombinedOutput(); err != nil {
		return fmt.Errorf("direct Rust link: %w\n%s", err, out)
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	run := exec.CommandContext(c.ctx, c.gust, append([]string{"--trace=json", "cargo"}, args...)...)
	run.Dir = dir
	run.Env = append(c.processEnv("native-target"), "GUST_ROUTE=remote",
		"GUST_CACHE_DIR="+filepath.Join(c.root, "native-cache"))
	out, err := run.CombinedOutput()
	if err != nil {
		return fmt.Errorf("worker Rust link: %w\n%s", err, out)
	}
	matched := false
	for line := range strings.SplitSeq(string(out), "\n") {
		var event struct {
			compilerEvent
			ToolSent     *int64 `json:"tool_sent_bytes"`
			WireReceived int64  `json:"wire_received_bytes"`
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.Event != "remote" || event.Name != "native_fixture" {
			continue
		}
		if event.ToolSent == nil || *event.ToolSent != 0 || event.WireReceived == 0 {
			return errors.New("native link did not reuse the worker runtime or record its wire bytes")
		}
		matched = true
	}
	if !matched {
		return fmt.Errorf("native fixture did not link remotely\n%s", out)
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return errors.New("worker-linked executable differs from direct link")
	}
	return nil
}
