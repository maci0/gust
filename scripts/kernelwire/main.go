// Command kernelwire measures a cold, local stand-in worker during Kbuild.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const worker = "gust-kernel-fixture"

type counts struct{ Sent, Received, Diagnostics int64 }

// Count the outermost pipes, including worker bootstrap and compiler setup.
// Leave a marker on failure so an interrupted stream cannot disappear.
func standIn(root string, args []string) error {
	if len(args) != 4 || args[0] != "exec" || args[1] != worker || args[2] != "--" {
		return errors.New("unexpected worker command")
	}
	dir := filepath.Join(root, "worker")
	marker, err := os.CreateTemp(filepath.Join(root, "streams"), "session-*")
	if err != nil {
		return err
	}
	defer marker.Close()
	cmd := exec.Command("/bin/sh", "-c", args[3])
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "LC_ALL=C"}
	// Include the remote shell command as well as the contents of the pipes.
	c := counts{Sent: int64(len(args[3]))}
	cmd.Stdin = io.TeeReader(os.Stdin, counter{&c.Sent})
	cmd.Stdout = io.MultiWriter(os.Stdout, counter{&c.Received})
	cmd.Stderr = io.MultiWriter(os.Stderr, counter{&c.Diagnostics})
	if err := cmd.Run(); err != nil {
		return err
	}
	return json.NewEncoder(marker).Encode(c)
}

type counter struct{ n *int64 }

func (c counter) Write(p []byte) (int, error) { *c.n += int64(len(p)); return len(p), nil }

type event struct {
	Event, Worker, Key, Name, Command, Reason string
	Cached                                    bool
	Inputs                                    int64 `json:"input_bytes"`
	Outputs                                   int64 `json:"output_bytes"`
	Sent                                      int64 `json:"wire_sent_bytes"`
	Received                                  int64 `json:"wire_received_bytes"`
}
type report struct {
	Actions, LocalC, Streams                    int
	RemoteC, RemoteAsm, LocalAsm                int
	sources                                     map[string]int
	Inputs, Outputs, ActionSent, ActionReceived int64
	counts
	Reduction float64
}

func summarize(trace io.Reader, dir string) (report, error) {
	return summarizeFor(trace, dir, "", nil)
}

func summarizeFor(trace io.Reader, dir, compiler string, embedded []string) (report, error) {
	r := report{sources: make(map[string]int)}
	keys := make(map[string]bool)
	driver := compiler
	if driver == "" {
		driver = "gcc"
	}
	scan := bufio.NewScanner(trace)
	scan.Buffer(nil, 16<<20)
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			return r, err
		}
		switch e.Event {
		case "local":
			if strings.HasPrefix(e.Reason, "worker ") || e.Reason == "native C worker unavailable" {
				return r, fmt.Errorf("unexpected fallback for %s: %s", e.Name, e.Reason)
			}
			if strings.HasSuffix(e.Name, ".c") {
				r.LocalC++
			}
			if compiler != "" && (strings.HasSuffix(e.Name, ".c") || strings.HasSuffix(e.Name, ".S")) {
				tool := "GCC"
				if compiler == "clang" {
					tool = "Clang"
				}
				if e.Command != compiler || !slices.Contains(embedded, e.Name) || r.sources[e.Name] != 0 ||
					e.Reason != e.Name+" reads files that "+tool+" does not report" {
					return r, fmt.Errorf("unexpected local compilation of %s: %s", e.Name, e.Reason)
				}
				r.LocalAsm++
				r.sources[e.Name]++
			}
		case "hit", "retry", "unavailable", "warning":
			return r, fmt.Errorf("unexpected %s for %s: %s", e.Event, e.Name, e.Reason)
		case "remote":
			if e.Worker != worker || e.Cached || e.Command != driver || len(e.Key) != 64 || e.Inputs <= 0 || e.Outputs <= 0 || e.Sent <= 0 || e.Received <= 0 {
				return r, fmt.Errorf("invalid cold worker trace for %s", e.Name)
			}
			if compiler != "" {
				if _, err := hex.DecodeString(e.Key); err != nil || keys[e.Key] {
					return r, fmt.Errorf("invalid or repeated action key for %s", e.Name)
				}
				keys[e.Key] = true
			}
			r.sources[e.Name]++
			switch filepath.Ext(e.Name) {
			case ".c":
				r.RemoteC++
			case ".S":
				r.RemoteAsm++
			}
			r.Actions++
			r.Inputs += e.Inputs
			r.Outputs += e.Outputs
			r.ActionSent += e.Sent
			r.ActionReceived += e.Received
		}
	}
	if err := scan.Err(); err != nil {
		return r, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return r, err
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return r, err
		}
		var c counts
		if err := json.Unmarshal(data, &c); err != nil || c.Sent <= 0 || c.Received <= 0 || c.Diagnostics < 0 {
			return r, fmt.Errorf("incomplete stream %s", f.Name())
		}
		r.Streams++
		r.Sent += c.Sent
		r.Received += c.Received
		r.Diagnostics += c.Diagnostics
	}
	if r.Actions == 0 || r.Sent < r.ActionSent || r.Received < r.ActionReceived {
		return r, errors.New("missing worker actions or stream bytes")
	}
	r.Reduction = 100 * (1 - float64(r.Sent+r.Received+r.Diagnostics)/float64(r.Inputs+r.Outputs))
	return r, nil
}

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", errors.New("empty artifact")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func run() error {
	if root := os.Getenv("KERNELWIRE_FIXTURE"); root != "" {
		return standIn(root, os.Args[1:])
	}
	tree := flag.String("tree", "", "prepared, clean Linux build tree")
	out := flag.String("out", "", "new private directory for logs and both stores")
	gust := flag.String("gust", "bin/gust", "packaged Gust executable")
	jobs := flag.Int("jobs", 8, "parallel jobs")
	reference := flag.String("reference", "", "directory with plain build artifacts")
	audit := flag.Bool("audit", false, "recheck a completed run without building")
	kbuild := flag.String("kbuild", "", "audit a tinyconfig comparison for gcc or clang")
	arch := flag.String("arch", "x86_64", "Kbuild target for the tinyconfig audit")
	limit := flag.Duration("timeout", time.Hour, "build timeout")
	flag.Parse()
	if *kbuild != "" {
		return auditKbuild(*tree, *out, *kbuild, *arch)
	}
	targets := flag.Args()
	if len(targets) == 0 {
		targets = []string{"vmlinux"}
	}
	if *tree == "" || *out == "" || *reference == "" || *jobs < 1 || *limit <= 0 {
		return errors.New("use -tree DIR -out NEWDIR -reference DIR [-jobs N] [vmlinux]")
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return errors.New("run with scripts/headless.sh")
	}
	root, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := filepath.Abs(*gust)
	if err != nil {
		return err
	}
	expected := map[string]string{}
	for _, name := range targets {
		if !filepath.IsLocal(name) || strings.HasPrefix(name, "-") || strings.Contains(name, "=") {
			return fmt.Errorf("invalid target %q", name)
		}
		if _, err := os.Lstat(filepath.Join(*tree, name)); !*audit && !os.IsNotExist(err) {
			return fmt.Errorf("target %s must be absent before build", name)
		}
		hash, err := digest(filepath.Join(*reference, name))
		if err != nil {
			return err
		}
		expected[name] = hash
	}
	if *audit {
		return verify(root, *tree, expected)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	for _, name := range []string{"home", "worker", "streams"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			return err
		}
	}
	log, err := os.Create(filepath.Join(root, "build.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	trace, err := os.Create(filepath.Join(root, "trace.log"))
	if err != nil {
		return err
	}
	defer trace.Close()
	ctx, cancel := context.WithTimeout(context.Background(), *limit)
	defer cancel()
	args := append([]string{"--trace=json", "make", fmt.Sprintf("-j%d", *jobs)}, targets...)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = *tree
	cmd.Stdout = log
	cmd.Stderr = trace
	cmd.Env = []string{
		"HOME=" + root + "/home", "PATH=/usr/bin:/bin", "LC_ALL=C.UTF-8", "CCACHE_DISABLE=1",
		"KBUILD_BUILD_USER=gust", "KBUILD_BUILD_HOST=worker", "KBUILD_BUILD_VERSION=1",
		"KBUILD_BUILD_TIMESTAMP=Thu Jan 1 00:00:00 UTC 1970", "SOURCE_DATE_EPOCH=0",
		"GUST_WORKERS=" + worker, "GUST_SORTIE=" + exe, "GUST_ROUTE=remote", "GUST_KEEPALIVE=off",
		"GUST_CONFIG=" + root + "/workers.json", "GUST_CACHE_DIR=" + root + "/cache", "KERNELWIRE_FIXTURE=" + root,
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kernel build (see build.log and trace.log): %w", err)
	}
	return verify(root, *tree, expected)
}

func verify(root, tree string, expected map[string]string) error {
	for name, want := range expected {
		got, err := digest(filepath.Join(tree, name))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s differs from plain build: got %s, expected %s", name, got, want)
		}
	}
	trace, err := os.Open(filepath.Join(root, "trace.log"))
	if err != nil {
		return err
	}
	defer trace.Close()
	r, err := summarize(trace, filepath.Join(root, "streams"))
	if err != nil {
		return err
	}
	if _, full := expected["vmlinux"]; full && r.Actions < 1000 {
		return fmt.Errorf("only %d remote actions, expected at least 1000 for a large build", r.Actions)
	}
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		return err
	}
	if _, full := expected["vmlinux"]; full && !r.meetsGoal() {
		return errors.New("worker traffic exceeds one percent of the unshared file baseline")
	}
	return nil
}

func (r report) meetsGoal() bool {
	return r.Sent+r.Received+r.Diagnostics <= (r.Inputs+r.Outputs)/100
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kernelwire:", err)
		os.Exit(1)
	}
}
