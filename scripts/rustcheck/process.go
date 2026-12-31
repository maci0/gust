package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func (c workerCheck) processEnv(target string) []string {
	return []string{"HOME=" + c.root, "CARGO_HOME=" + filepath.Join(c.root, "cargo"), "RUSTC=" + c.rustc,
		"PATH=" + filepath.Dir(c.cargo) + ":" + filepath.Dir(c.rustc) + ":/usr/bin:/bin",
		"CARGO_TARGET_DIR=" + filepath.Join(c.root, target), "GUST_WORKERS=gust-rust-fixture",
		"GUST_SORTIE=" + filepath.Join(c.root, "sortie"), "GUST_CONFIG=" + filepath.Join(c.root, "workers.json"),
		"GUST_CACHE_DIR=" + filepath.Join(c.root, "cache"), "FIXTURE_ROOT=" + c.root, "GUST_KEEPALIVE=off", "GUST_ROUTE=local"}
}

func (c workerCheck) checkTerminal() error {
	project := filepath.Join(c.root, "terminal")
	if err := os.MkdirAll(filepath.Join(project, "src"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(project, "Cargo.toml"), []byte("[package]\nname='terminal_fixture'\nversion='0.1.0'\nedition='2021'\n"), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(project, "src", "main.rs"), []byte(`
fn main() {
    let mut line = String::new();
    std::io::stdin().read_line(&mut line).unwrap();
    println!("terminal-read:{}", line.trim_end());
}
`), 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	gust := "'" + strings.ReplaceAll(c.gust, "'", "'\"'\"'") + "'"
	cmd := exec.CommandContext(ctx, "script", "-q", "-e", "-c", gust+" cargo run --offline --quiet", "/dev/null")
	cmd.Dir, cmd.Env = project, c.processEnv("terminal-target")
	cmd.Stdin = strings.NewReader("fixture input\n")
	output, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("terminal-read:fixture input")) {
		return fmt.Errorf("Cargo program failed to read from a pseudo-terminal: %v\n%s", err, output)
	}
	return nil
}

func (c workerCheck) checkInterrupt() error {
	ctx, cancel := context.WithTimeout(c.ctx, 25*time.Second)
	defer cancel()
	marker := filepath.Join(c.root, "interrupted-compiler")
	cmd := exec.CommandContext(ctx, c.gust, "cargo", "build", "--release", "--offline", "--lib", "-j", "2")
	cmd.Dir = filepath.Join(c.root, "project")
	cmd.Env = append(c.processEnv("interrupt-target"),
		"GUST_RUST_LOCAL_PACKAGES=sample", "FIXTURE_INTERRUPT_PID="+marker)
	var output bytes.Buffer
	cmd.Stderr, cmd.Stdout = &output, &output
	if err := cmd.Start(); err != nil {
		return err
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var pid int
	for pid == 0 {
		if data, err := os.ReadFile(marker); err == nil {
			pid, _ = strconv.Atoi(string(data))
		}
		select {
		case err := <-waited:
			return fmt.Errorf("Cargo exited before the interrupt marker: %v\n%s", err, &output)
		case <-ctx.Done():
			<-waited
			return fmt.Errorf("no compiler interrupt marker: %w\n%s", ctx.Err(), &output)
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer func() {
		if runningProcess(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}()
	if !runningProcess(pid) {
		return errors.New("compiler exited before the interruption test")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	if err := <-waited; err == nil {
		return errors.New("an interrupted Cargo build succeeded")
	}
	for runningProcess(pid) {
		select {
		case <-ctx.Done():
			return errors.New("compiler was still running after Gust exited")
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil
}

func runningProcess(pid int) bool {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	// An exited process may still await its parent's wait call.
	end := bytes.LastIndex(data, []byte(") "))
	return end >= 0 && end+2 < len(data) && data[end+2] != 'Z' && data[end+2] != 'X'
}
