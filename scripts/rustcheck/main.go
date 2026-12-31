// Command rustcheck tests which rustc outputs are safe to use as cache evidence.
// It compiles synthetic libraries in a private directory and runs no Rust code.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/rustcheck [options]

OPTIONS
  -rustc PATH   Installed compiler executable (default rustc on PATH)
  -tmp DIR      Parent of the disposable fixture (default system temp)
  -gust PATH    Run the offline worker checks with this Gust executable
  -cargo PATH   Cargo for the worker checks (default cargo on PATH)
  -rustc-on-path PATH  Test enrollment with a different compiler on PATH
  -native-link  Also compare a thin-LTO executable linked by the worker

EXAMPLES
  scripts/headless.sh go run ./scripts/rustcheck         Use system temp
  scripts/headless.sh go run ./scripts/rustcheck -tmp .  Use this directory
`

const source = `include!(concat!(env!("OUT_DIR"), "/generated.rs"));
pub const VALUE: usize = dep::VALUE + GENERATED + env!("GUST_CHECK_VALUE").len();
`

type compiler struct {
	exe, dir string
}

func (c compiler) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.exe, args...)
	cmd.Dir = c.dir
	cmd.Env = []string{"HOME=" + c.dir, "TMPDIR=" + c.dir, "LC_ALL=C", "OUT_DIR=generated"}
	return cmd
}

func (c compiler) build(ctx context.Context, args ...string) *exec.Cmd {
	// Keep a fresh fixture path from changing rustc's embedded metadata.
	cmd := c.command(ctx, "--edition=2021", "--crate-type=rlib", "--remap-path-prefix="+c.dir+"=/gust-rustcheck")
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

func (c compiler) dependency(ctx context.Context, value int) ([32]byte, error) {
	path := filepath.Join(c.dir, "dep.rs")
	code := fmt.Sprintf("pub const VALUE: usize = %d;\n", value)
	if err := os.WriteFile(path, []byte(code), 0600); err != nil {
		return [32]byte{}, err
	}
	cmd := c.build(ctx, "dep.rs")
	if out, err := cmd.CombinedOutput(); err != nil {
		return [32]byte{}, fmt.Errorf("compile dependency: %w\n%s", err, out)
	}
	// Only the external library should vary between consumer builds.
	if err := os.Remove(path); err != nil {
		return [32]byte{}, err
	}
	return digest(c.dir, "libdep.rlib")
}

func digest(dir, path string) ([32]byte, error) {
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err == nil && len(data) == 0 {
		err = fmt.Errorf("empty artifact %s", path)
	}
	return sha256.Sum256(data), err
}

type snapshot struct {
	deps, metadata, library [32]byte
}

func (c compiler) consumer(ctx context.Context, fail bool) (snapshot, error) {
	// Reuse the same paths and argv. Every artifact must come from this run.
	dir := filepath.Join(c.dir, "out")
	if err := os.Mkdir(dir, 0700); err != nil {
		return snapshot{}, err
	}
	defer os.RemoveAll(dir)

	cmd := c.build(ctx, "--extern", "dep=libdep.rlib",
		"--out-dir", "out", "--emit=dep-info,metadata,link", "--error-format=json", "--json=artifacts", "consumer.rs")
	if !fail {
		cmd.Env = append(cmd.Env, "GUST_CHECK_VALUE=alpha")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if fail && (cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1) {
		return snapshot{}, fmt.Errorf("expected exit 1 for missing GUST_CHECK_VALUE, got %v\n%s", err, &stderr)
	}
	if !fail && err != nil {
		return snapshot{}, fmt.Errorf("compile consumer: %w\n%s", err, &stderr)
	}
	if err := checkMessages(stderr.Bytes(), fail); err != nil {
		return snapshot{}, fmt.Errorf("%w\n%s", err, &stderr)
	}

	deps, err := os.ReadFile(filepath.Join(dir, "consumer.d"))
	if err != nil {
		return snapshot{}, err
	}
	if fail {
		if !bytes.Contains(deps, []byte("consumer.rs")) {
			return snapshot{}, fmt.Errorf("missing consumer source in failed dep-info: %s", deps)
		}
		return snapshot{}, nil
	}
	for _, want := range []string{"consumer.rs", "generated/generated.rs", "# env-dep:OUT_DIR=generated", "# env-dep:GUST_CHECK_VALUE=alpha"} {
		if !bytes.Contains(deps, []byte(want)) {
			return snapshot{}, fmt.Errorf("dep-info missing %q: %s", want, deps)
		}
	}
	if bytes.Contains(deps, []byte("libdep.rlib")) || bytes.Contains(deps, []byte("dep.rs")) {
		return snapshot{}, fmt.Errorf("dep-info now lists the external dependency: %s", deps)
	}
	metadata, err := digest(dir, "libconsumer.rmeta")
	if err != nil {
		return snapshot{}, err
	}
	library, err := digest(dir, "libconsumer.rlib")
	return snapshot{sha256.Sum256(deps), metadata, library}, err
}

func checkMessages(stderr []byte, wantError bool) error {
	var notified, missingValue bool
	for line := range bytes.Lines(stderr) {
		var event struct {
			Type                           string `json:"$message_type"`
			Artifact, Emit, Level, Message string
		}
		if err := json.Unmarshal(line, &event); err != nil {
			return fmt.Errorf("invalid rustc event: %w", err)
		}
		if event.Type == "artifact" && event.Emit == "dep-info" && event.Artifact == "out/consumer.d" {
			notified = true
		}
		if event.Type == "diagnostic" && event.Level == "error" && strings.Contains(event.Message, "GUST_CHECK_VALUE") {
			missingValue = true
		}
	}
	if !notified {
		return fmt.Errorf("missing rustc dep-info artifact notification")
	}
	if wantError != missingValue {
		return fmt.Errorf("expected missing GUST_CHECK_VALUE diagnostic = %t", wantError)
	}
	return nil
}

func check(ctx context.Context, rustc, tmp string, out io.Writer) error {
	path, err := exec.LookPath(rustc)
	if err != nil {
		return err
	}
	exe, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(tmp, "gust-rustcheck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	base, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	c := compiler{exe, base}
	version, err := c.command(ctx, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("rustc version: %w\n%s", err, version)
	}
	fmt.Fprintf(out, "COMPILER\n  %s\n", strings.TrimSpace(string(version)))
	if err := os.Mkdir(filepath.Join(base, "generated"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(base, "generated", "generated.rs"), []byte("const GENERATED: usize = 3;\n"), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(base, "consumer.rs"), []byte(source), 0600); err != nil {
		return err
	}

	first, err := c.dependency(ctx, 1)
	if err != nil {
		return err
	}
	before, err := c.consumer(ctx, false)
	if err != nil {
		return err
	}
	control, err := c.consumer(ctx, false)
	if err != nil {
		return err
	}
	if before != control {
		return fmt.Errorf("identical input produced different outputs")
	}
	second, err := c.dependency(ctx, 2)
	if err != nil {
		return err
	}
	after, err := c.consumer(ctx, false)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "\nSHA-256 PREFIX       ORIGINAL      CHANGED")
	fmt.Fprintf(out, "  libdep.rlib        %x  %x\n", first[:6], second[:6])
	fmt.Fprintf(out, "  consumer.d         %x  %x\n", before.deps[:6], after.deps[:6])
	fmt.Fprintf(out, "  libconsumer.rmeta  %x  %x\n", before.metadata[:6], after.metadata[:6])
	fmt.Fprintf(out, "  libconsumer.rlib   %x  %x\n", before.library[:6], after.library[:6])
	if first == second || before.deps != after.deps || before.metadata == after.metadata || before.library == after.library {
		return fmt.Errorf("expected changed dependency, metadata and library with identical dep-info")
	}
	if _, err := c.consumer(ctx, true); err != nil {
		return err
	}
	fmt.Fprintln(out, "\nCHECKS\n  PASS  Unchanged inputs reproduced all consumer outputs")
	fmt.Fprintln(out, "  PASS  Dep-info recorded generated source and environment values")
	fmt.Fprintln(out, "  PASS  New --extern contents changed .rlib and .rmeta with identical dep-info")
	fmt.Fprintln(out, "  PASS  rustc exited 1 after writing and announcing consumer.d")
	return nil
}

func main() {
	flag.Usage = func() { fmt.Fprint(flag.CommandLine.Output(), usage) }
	rustc := flag.String("rustc", "rustc", "")
	tmp := flag.String("tmp", "", "")
	gust := flag.String("gust", "", "")
	cargo := flag.String("cargo", "cargo", "")
	pathRustc := flag.String("rustc-on-path", "", "")
	nativeLink := flag.Bool("native-link", false, "")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	var err error
	if *gust == "" {
		err = check(ctx, *rustc, *tmp, os.Stdout)
	} else {
		err = checkWorkers(ctx, *gust, *rustc, *cargo, *pathRustc, *tmp, *nativeLink, os.Stdout)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rustcheck:", err)
		os.Exit(1)
	}
}
