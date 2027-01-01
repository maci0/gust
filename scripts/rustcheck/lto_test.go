package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gust/internal/store"
	"gust/scripts/internal/zigcheck"
)

var workspaceLTO = flag.Bool("rust-lto", false, "sample two native ThinLTO links on one offline worker")

const functionsPerCrate = 128

func checkConcurrentLinks(t *testing.T) {
	if *workspaceLive || *workspaceWorkers != 1 || *workspaceBase != "" || *workspaceSize < 1 {
		t.Fatal("-rust-lto requires one offline worker, one Gust executable and a positive -rust-size")
	}
	gust, err := filepath.Abs(*workspaceGust)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("", "gust-lto-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := zigcheck.Setup(root, "/usr/bin/false"); err != nil {
		t.Fatal(err)
	}
	cfg, err := zigcheck.Configuration(false, "gust-lto")
	if err != nil {
		t.Fatal(err)
	}
	cfg.WorkerSlots = 2
	env, err := zigcheck.Environment(root, "/usr/bin/false", "", "cache", cfg, false, false)
	if err != nil {
		t.Fatal(err)
	}
	rustc := os.Getenv("GUST_TEST_RUSTC")
	if rustc == "" {
		rustc = "/usr/bin/rustc"
	}
	target := filepath.Join(root, "target")
	env = append(env, "RUSTC="+rustc, "CARGO_HOME="+filepath.Join(root, "cargo"),
		"CARGO_TARGET_DIR="+target, "GUST_RUST_LOCAL_JOBS=2", "GUST_RUST_SCAN_JOBS=2", "TMPDIR="+root)
	want := ltoGraph(t, root, *workspaceSize)
	var reference []store.File
	for _, route := range []string{"plain", "worker"} {
		if err := os.RemoveAll(target); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(filepath.Dir(rustc), "cargo")
		args := []string{"build", "--offline", "--release", "-j2"}
		if route == "worker" {
			exe, args = gust, append([]string{"--trace=json", "cargo"}, args...)
		}
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Env, cmd.Dir = env, filepath.Join(root, "project")
		var log bytes.Buffer
		cmd.Stdout, cmd.Stderr = &log, &log
		start := time.Now()
		peak, err := measureLinks(cmd)
		if err != nil {
			t.Fatalf("%s ThinLTO: %v\n%s", route, err, &log)
		}
		t.Logf("%s libraries=%d functions=%d links=%d samples=%d concurrent=%d peak_pss_kib=%d wall_ms=%d cpu_ms=%d",
			route, *workspaceSize, *workspaceSize*functionsPerCrate, len(peak.seen), peak.samples, peak.concurrent, peak.kib,
			time.Since(start).Milliseconds(), (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Milliseconds())
		if route == "worker" {
			verifyLinks(t, log.Bytes(), *workspaceSize)
		}
		dir := filepath.Join(target, "release")
		for _, name := range []string{"east", "west"} {
			result := want[name]
			if !peak.seen[name] {
				t.Fatalf("%s missing memory observations for %s", route, name)
			}
			got, err := exec.CommandContext(t.Context(), filepath.Join(dir, name)).Output()
			if err != nil || string(got) != fmt.Sprintln(result) {
				t.Fatalf("%s %s returned %q, want %d: %v", route, name, got, result, err)
			}
		}
		files := ltoArtifacts(t, dir)
		if route == "plain" {
			reference = files
		} else if !slices.Equal(files, reference) {
			t.Fatal("worker ThinLTO outputs differ from plain Cargo")
		}
	}
}

func ltoGraph(t *testing.T, root string, count int) map[string]uint64 {
	t.Helper()
	c := workerCheck{root: root}
	write := func(name, data string) {
		t.Helper()
		if err := c.write(name, data); err != nil {
			t.Fatal(err)
		}
	}
	write("Cargo.toml", "[workspace]\nresolver='2'\nmembers=['app','leaf*']\ndefault-members=['app']\n[profile.release]\nlto='thin'\ncodegen-units=1\nstrip=true\n")
	pkg := func(name string) string {
		return fmt.Sprintf("[package]\nname='%s'\nversion='0.1.0'\nedition='2021'\n", name)
	}
	var deps, calls strings.Builder
	for i := range count {
		name := fmt.Sprintf("leaf%03d", i)
		write(name+"/Cargo.toml", pkg(name))
		var code, body strings.Builder
		for j := range functionsPerCrate {
			fmt.Fprintf(&code, "#[inline(never)] fn step%d(x:u64)->u64{x.rotate_left(13).wrapping_mul(1664525).wrapping_add(%d)}\n", j, 1+i*functionsPerCrate+j)
			fmt.Fprintf(&body, "x=step%d(x);\n", j)
		}
		fmt.Fprintf(&code, "pub fn apply(mut x:u64)->u64{%sx}\n", body.String())
		write(name+"/src/lib.rs", code.String())
		fmt.Fprintf(&calls, "x=%s::apply(x);\n", name)
		fmt.Fprintf(&deps, "%s={path='../%s'}\n", name, name)
	}
	write("app/Cargo.toml", pkg("app")+"[dependencies]\n"+deps.String())
	want := make(map[string]uint64)
	for i, name := range []string{"east", "west"} {
		x := uint64(i + 1)
		write("app/src/bin/"+name+".rs", fmt.Sprintf("fn main(){let mut x=std::hint::black_box(%du64);\n%sprintln!(\"{}\",x);}\n", x, calls.String()))
		for j := range count * functionsPerCrate {
			x = (x<<13|x>>51)*1664525 + uint64(j+1)
		}
		want[name] = x
	}
	return want
}

func verifyLinks(t *testing.T, log []byte, count int) {
	t.Helper()
	expect := map[string]bool{"east": true, "west": true}
	for i := range count {
		expect[fmt.Sprintf("leaf%03d", i)] = true
	}
	for line := range bytes.Lines(log) {
		var e workspaceEvent
		if json.Unmarshal(line, &e) != nil || e.Command != "rustc" {
			continue
		}
		if e.Event != "remote" || !expect[e.Name] || e.Worker != "gust-lto" || e.Cached || e.WireReceived == 0 {
			t.Fatalf("unexpected ThinLTO action: %s", line)
		}
		delete(expect, e.Name)
	}
	if len(expect) != 0 {
		t.Fatalf("missing worker actions %v\n%s", expect, log)
	}
}

func ltoArtifacts(t *testing.T, dir string) []store.File {
	t.Helper()
	var files []store.File
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() != "east" && d.Name() != "west" &&
			!slices.Contains([]string{".d", ".rlib", ".rmeta"}, filepath.Ext(path)) {
			return err
		}
		f, err := store.Describe(path, strings.TrimPrefix(path, dir+"/"))
		files = append(files, f)
		return err
	})
	if err != nil || len(files) < *workspaceSize*3+2 {
		t.Fatal("incomplete link artifacts", len(files), err)
	}
	return files
}
