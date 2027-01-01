// Package gocheck exercises the real Go driver against an isolated worker.
package gocheck

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gust/scripts/internal/zigcheck"
)

var gust = flag.String("gust", "", "Gust executable (default builds a temporary binary)")
var live = flag.Bool("live", false, "use explicitly enrolled workers")
var workers = flag.String("workers", "", "comma-separated subset of enrolled workers")

// Implement the read-only Go cache protocol in the test executable. Recording
// each get proves that Go kept the caller's cache program active.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "__cache" {
		fmt.Println(`{"KnownCommands":["get"]}`)
		requests := json.NewDecoder(os.Stdin)
		var req struct {
			ID      int64
			Command string
		}
		for requests.Decode(&req) == nil {
			if req.Command != "get" || os.WriteFile(os.Args[2], []byte("get"), 0600) != nil {
				os.Exit(1)
			}
			fmt.Printf("{\"ID\":%d,\"Miss\":true}\n", req.ID)
		}
		return
	}
	os.Exit(m.Run())
}

type event struct {
	Event, Command, Worker, Reason, Name string
	Cached                               bool
	Send                                 int64 `json:"wire_sent_bytes"`
	Recv                                 int64 `json:"wire_received_bytes"`
	Tool                                 int64 `json:"tool_wire_sent_bytes"`
}

func TestGo(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Go workers need Linux amd64")
	}
	if !*live && exec.Command("/usr/bin/bwrap", "--unshare-all", "--ro-bind", "/", "/", "/bin/true").Run() != nil {
		t.Skip("Bubblewrap user namespaces unavailable")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.MkdirTemp("", "go-check-")
	must(err)
	defer os.RemoveAll(root)
	driver, err := exec.LookPath("go")
	must(err)
	bin, err := filepath.Abs(*gust)
	must(err)
	if *gust == "" {
		bin = filepath.Join(root, "gust")
		if out, err := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, "../../cmd/gust").CombinedOutput(); err != nil {
			t.Fatalf("build Gust: %v %s", err, out)
		}
	}
	names := *workers
	if !*live {
		names = "gust-go"
	}
	cfg, err := zigcheck.Configuration(*live, names)
	must(err)
	must(zigcheck.Setup(root, driver))
	project := filepath.Join(root, "project", "go module")
	must(os.CopyFS(project, os.DirFS("../../examples/go")))
	write := func(name, contents string) { must(os.WriteFile(filepath.Join(project, name), []byte(contents), 0600)) }
	write("go.mod", "module gust/examples/go\n\ngo 1.27\n")
	const source = "word/word_amd64.go"
	body, err := os.ReadFile(filepath.Join(project, source))
	must(err)
	edit := func(value string) { write(source, strings.Replace(string(body), "Answer = 42", "Answer = "+value, 1)) }
	cgo := "0"
	cacheProgram := ""
	env := func(fail bool) []string {
		env, err := zigcheck.Environment(root, driver, "", "cache", cfg, *live, fail)
		must(err)
		return append(env, "GOENV=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOMAXPROCS=2", "GOCACHEPROG="+cacheProgram, "CGO_ENABLED="+cgo, "GOCOVERDIR="+os.Getenv("GOCOVERDIR"), "GUST_WORKER_SLOTS=1")
	}
	type result struct {
		data   []byte
		events []event
	}
	build := func(label string, wrapped, fail bool, extra ...string) result {
		t.Helper()
		route := "plain"
		if wrapped {
			route = "gust"
		}
		args := append([]string{"build", "-trimpath", "-o", "output"}, extra...)
		exe := driver
		if wrapped {
			exe = bin
			args = append([]string{"--trace=json", "go"}, args...)
		}
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = project
		cmd.Env = append(env(fail), "GOCACHE="+filepath.Join(root, "cache-"+route))
		start := time.Now()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", route, label, err, out)
		}
		elapsed := time.Since(start)
		var r result
		r.data, err = os.ReadFile(filepath.Join(project, "output"))
		must(err)
		must(os.Remove(filepath.Join(project, "output")))
		var wire int64
		for line := range bytes.SplitSeq(bytes.TrimSpace(out), []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			var e event
			if json.Unmarshal(line, &e) != nil {
				t.Fatalf("%s unexpected output: %s", label, line)
			}
			if e.Event == "remote" && !slices.Contains(cfg.Workers, e.Worker) {
				t.Fatalf("unexpected worker %s", e.Worker)
			}
			wire += e.Send + e.Recv + e.Tool
			if e.Event == "remote" || e.Command == "go link" || e.Command == "go cgo" || e.Reason != "local Go tool" {
				r.events = append(r.events, e)
			}
		}
		t.Logf("%s %s wall=%v cpu=%v peak-rss-KiB=%d wire=%d events=%+v", route, label, elapsed, cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime(), cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss, wire, r.events)
		return r
	}
	pair := func(label string, fail bool, extra ...string) result {
		t.Helper()
		plain := build(label, false, false, extra...)
		wrapped := build(label, true, fail, extra...)
		if !bytes.Equal(plain.data, wrapped.data) {
			t.Fatalf("%s differs from plain Go", label)
		}
		return wrapped
	}
	check := func(r result, want ...string) {
		t.Helper()
		var got []string
		for _, e := range r.events {
			got = append(got, e.Event+" "+e.Command)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	archive := pair("archive", false, "./word")
	check(archive, "remote go asm", "remote go compile", "remote go asm")
	replay := pair("worker replay", false, "-a", "./word")
	check(replay, "remote go asm", "remote go compile", "remote go asm")
	for _, e := range replay.events {
		if !e.Cached {
			t.Fatal("worker missed unchanged package")
		}
	}
	binary := pair("binary", false, ".")
	check(binary, "remote go compile", "local go link")
	warm := pair("Go cache", false, ".")
	for _, e := range warm.events {
		if e.Event == "remote" {
			t.Fatal("Go cache miss")
		}
	}
	write("greeting.txt", "changed")
	changed := pair("embed edit", false, ".")
	check(changed, "remote go compile", "local go link")
	if bytes.Equal(binary.data, changed.data) {
		t.Fatal("embedded data edit ignored")
	}
	edit("43")
	edited := pair("export edit", false, ".")
	check(edited, "remote go asm", "remote go compile", "remote go asm", "remote go compile", "local go link")
	if bytes.Equal(edited.data, changed.data) {
		t.Fatal("source edit ignored")
	}
	check(pair("explicit wrapper", false, "-a", "-toolexec=/usr/bin/env", "./word"), "local go")
	check(pair("outage", true, "-a", "./word"), "local go asm", "local go compile", "local go asm")
	if !*live {
		test, err := os.Executable()
		must(err)
		marker := filepath.Join(root, "get")
		cacheProgram = fmt.Sprintf("'%s' __cache '%s'", test, marker)
		cached := build("GOCACHEPROG", true, false, "./word")
		check(cached, "remote go asm", "remote go compile", "remote go asm")
		if data, err := os.ReadFile(marker); err != nil || string(data) != "get" {
			t.Fatal("Go cache program was bypassed")
		}
		cacheProgram = ""
		original := bin
		bin = filepath.Join(root, "unquotable'gust")
		payload, err := os.ReadFile(original)
		must(err)
		must(os.WriteFile(bin, payload, 0700))
		check(pair("quoted launcher", false, "-a", "./word"), "local go")
		bin = original
	}
	if _, err := exec.LookPath("cc"); err == nil && !*live {
		cgo = "1"
		must(os.Mkdir(filepath.Join(project, "native"), 0700))
		write("native/value.go", "package native\nimport \"C\"\nvar N C.int = 17\n")
		native := pair("cgo", false, "./native")
		if !slices.ContainsFunc(native.events, func(e event) bool { return e.Command == "go cgo" }) ||
			slices.ContainsFunc(native.events, func(e event) bool { return e.Event != "local" }) {
			t.Fatalf("cgo escaped the client: %v", native.events)
		}
		cgo = "0"
	}
	edit("undefined")
	diagnostics := func(exe string, args ...string) []byte {
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = project
		cmd.Env = append(env(false), "GOCACHE="+filepath.Join(root, "cache-gust"))
		out, err := cmd.CombinedOutput()
		if err == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "undefined") {
			t.Fatalf("expected compile error: %v %s", err, out)
		}
		return out
	}
	want := diagnostics(driver, "build", "-trimpath", "./word")
	if got := diagnostics(bin, "go", "build", "-trimpath", "./word"); !bytes.Equal(got, want) {
		t.Fatalf("diagnostics differ: %q vs %q", want, got)
	}
}
