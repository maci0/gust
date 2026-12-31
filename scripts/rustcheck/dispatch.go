package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The local macro holds the only local compiler slot until Sortie sees an
// eligible compilation. The other crate's build script holds it back until
// the macro starts, making the ordering independent of Cargo's scheduling.
const dispatcherGate = `
fn wait_for(path: &std::path::Path) {
    let end = std::time::Instant::now() + std::time::Duration::from_secs(30);
    while !path.exists() {
        assert!(std::time::Instant::now() < end, "timed out waiting for {}", path.display());
        std::thread::sleep(std::time::Duration::from_millis(10));
    }
}
`

func (c workerCheck) checkDispatch() error {
	fixture := filepath.Join(c.root, "dispatch")
	for _, input := range []struct{ name, content string }{
		{"Cargo.toml", "[workspace]\nmembers=['blocked','macros','eligible']\nresolver='2'\n"},
		{"blocked/Cargo.toml", "[package]\nname='blocked'\nversion='0.1.0'\nedition='2021'\n[dependencies]\ngate={path='../macros'}\n"},
		{"blocked/src/lib.rs", "gate::hold!();\n"},
		{"macros/Cargo.toml", "[package]\nname='gate'\nversion='0.1.0'\nedition='2021'\n[lib]\nproc-macro=true\n"},
		{"macros/src/lib.rs", dispatcherGate + `
#[proc_macro]
pub fn hold(_: proc_macro::TokenStream) -> proc_macro::TokenStream {
    let root = std::path::PathBuf::from(std::env::var_os("FIXTURE_ROOT").unwrap());
    std::fs::write(root.join("local-slot-held"), "").unwrap();
    wait_for(&root.join("contacts"));
    prog()
}
fn prog() -> proc_macro::TokenStream {
    "pub fn held_local_slot() {}".parse().unwrap()
}
`},
		{"eligible/Cargo.toml", "[package]\nname='eligible'\nversion='0.1.0'\nedition='2021'\n"},
		{"eligible/src/lib.rs", "pub fn ready() -> bool { true }\n"},
		{"eligible/build.rs", dispatcherGate + `
fn main() {
    let root = std::path::PathBuf::from(std::env::var_os("FIXTURE_ROOT").unwrap());
    wait_for(&root.join("local-slot-held"));
}
`},
	} {
		path := filepath.Join(fixture, input.name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(input.content), 0600); err != nil {
			return err
		}
	}
	for _, name := range []string{"contacts", "down"} {
		if err := os.Remove(filepath.Join(c.root, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	cmd := exec.CommandContext(c.ctx, c.gust, "--trace=json", "cargo", "build", "--workspace", "--release", "--offline", "-j", "4")
	cmd.Dir = fixture
	cmd.Env = []string{"HOME=" + c.root, "CARGO_HOME=" + filepath.Join(c.root, "cargo"), "RUSTC=" + c.rustc,
		"PATH=" + filepath.Dir(c.cargo) + ":" + filepath.Dir(c.rustc) + ":/usr/bin:/bin",
		"GUST_CONFIG=" + filepath.Join(c.root, "workers.json"), "GUST_CACHE_DIR=" + filepath.Join(c.root, "cache"),
		"GUST_WORKERS=gust-rust-fixture", "GUST_SORTIE=" + filepath.Join(c.root, "sortie"),
		"FIXTURE_ROOT=" + c.root, "GUST_KEEPALIVE=off", "GUST_ROUTE=remote", "GUST_RUST_LOCAL_JOBS=1", "GUST_RUST_SCAN_JOBS=1", "GUST_RUST_LOCAL_PACKAGES=blocked"}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("Rust dispatch while a local slot is held: %w\n%s", err, output)
	}
	remote, blocked := false, false
	for line := range strings.SplitSeq(string(output), "\n") {
		var e compilerEvent
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		remote = remote || e.Name == "eligible" && e.Event == "remote"
		blocked = blocked || e.Name == "blocked" && e.Event == "local" && strings.Contains(e.Reason, "GUST_RUST_LOCAL_PACKAGES")
	}
	if remote && blocked {
		return nil
	}
	return fmt.Errorf("eligible Rust job failed to use a worker while the local compiler slot was held\n%s", output)
}
