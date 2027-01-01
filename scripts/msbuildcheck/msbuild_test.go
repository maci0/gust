// Package msbuildcheck verifies native actions in a real SDK build.
package msbuildcheck

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gust/scripts/internal/zigcheck"
)

var gust = flag.String("gust", "", "Gust executable (default builds a temporary binary)")
var sdkVersion = flag.String("sdk", "", "exact installed SDK version (default selected by dotnet)")

// Exec generates new hexadecimal codes for GCC diagnostics on every SDK
// invocation. Keep the location, message, command and MSBuild error code.
var gccDiagnostic = regexp.MustCompile(`^(answer\.[ch]\([0-9]+,[0-9]+\): error )G[0-9A-F]{1,8}:`)

type event struct {
	Event, Command, Worker, Name, Reason string
	Sent                                 int64 `json:"wire_sent_bytes"`
	Received                             int64 `json:"wire_received_bytes"`
	Tool                                 int64 `json:"tool_wire_sent_bytes"`
}

type result struct {
	files  map[string][]byte
	events []event
	output string
}

func TestMSBuild(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native GCC workers need Linux amd64")
	}
	driver, err := exec.LookPath("dotnet")
	if err != nil {
		t.Skip("dotnet unavailable")
	}
	if _, err := os.Stat("/usr/bin/gcc"); err != nil || exec.Command("/usr/bin/bwrap", "--unshare-all", "--ro-bind", "/", "/", "/bin/true").Run() != nil {
		t.Skip("requires GCC and Bubblewrap")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.MkdirTemp("", "msbuild-")
	must(err)
	defer os.RemoveAll(root)
	bin, err := filepath.Abs(*gust)
	must(err)
	if *gust == "" {
		bin = filepath.Join(root, "gust")
		if out, err := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, "../../cmd/gust").CombinedOutput(); err != nil {
			t.Fatalf("building Gust: %v %s", err, out)
		}
	}
	config, err := zigcheck.Configuration(false, "gust-msbuild")
	must(err)
	must(zigcheck.Setup(root, driver))
	project := filepath.Join(root, "project", "mixed project")
	must(os.CopyFS(project, os.DirFS("../../examples/msbuild")))
	if *sdkVersion != "" {
		selection, err := json.Marshal(map[string]any{"sdk": map[string]string{"version": *sdkVersion, "rollForward": "disable"}})
		must(err)
		must(os.WriteFile(filepath.Join(project, "global.json"), selection, 0600))
	}
	env := func(outage bool) []string {
		e, err := zigcheck.Environment(root, driver, "", "cache", config, false, outage)
		must(err)
		return append(e, "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1", "DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1",
			"DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1", "DOTNET_PROCESSOR_COUNT=2", "DOTNET_CLI_UI_LANGUAGE=en-US",
			"MSBUILDDISABLENODEREUSE=1", "DOTNET_CLI_USE_MSBUILD_SERVER=0", "DOTNET_CLI_HOME="+root+"/home",
			"NUGET_PACKAGES="+root+"/nuget", "GUST_WORKER_SLOTS=1", "GOCOVERDIR="+os.Getenv("GOCOVERDIR"))
	}
	sdk := exec.CommandContext(t.Context(), driver, "--version")
	sdk.Dir, sdk.Env = project, env(false)
	version, err := sdk.CombinedOutput()
	if err != nil && *sdkVersion == "" {
		t.Skipf("dotnet SDK unavailable: %s", version)
	}
	if err != nil || *sdkVersion != "" && strings.TrimSpace(string(version)) != *sdkVersion {
		t.Fatalf("SDK selection failed: %s", version)
	}
	t.Logf("SDK %s", bytes.TrimSpace(version))
	compile := func(label, verb string, wrapped, clean bool, options ...string) result {
		t.Helper()
		if clean {
			for _, name := range []string{"bin", "obj"} {
				must(os.RemoveAll(filepath.Join(project, name)))
			}
		}
		args := []string{verb, "Mixed.csproj", "-nologo", "-m:1", "-nr:false", "-v:q", "-clp:NoSummary", "-p:UseSharedCompilation=false"}
		if verb == "msbuild" {
			args = append(args, "-restore")
		}
		args = append(args, options...)
		exe := driver
		if wrapped {
			exe = bin
			args = append([]string{"--trace=json", "dotnet"}, args...)
		}
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Env, cmd.Dir = env(label == "outage"), project
		// Both routes start with an empty SDK home so first-use messages
		// and workload checks occur on the same build.
		home := "plain"
		if wrapped {
			home = "gust"
		}
		cmd.Env = append(cmd.Env, "DOTNET_CLI_HOME="+filepath.Join(root, "sdk-"+home))
		start := time.Now()
		out, err := cmd.CombinedOutput()
		wall := time.Since(start)
		if label == "broken" {
			if err == nil || cmd.ProcessState.ExitCode() != 1 || !bytes.Contains(out, []byte("broken_header")) {
				t.Fatalf("expected header rejection: %v %s", err, out)
			}
		} else if err != nil {
			t.Fatalf("%s %v %s", label, err, out)
		}
		r := result{files: map[string][]byte{}}
		var wire int64
		var delegated bool
		for line := range strings.SplitSeq(string(out), "\n") {
			// The SDK prints wall time even with NoSummary. Keep every diagnostic.
			if strings.HasPrefix(line, "Time Elapsed ") {
				continue
			}
			var e event
			if !wrapped || json.Unmarshal([]byte(line), &e) != nil || e.Event == "" {
				r.output += gccDiagnostic.ReplaceAllString(line, "${1}G:") + "\n"
				continue
			}
			if e.Event == "local" && e.Command == "dotnet" && strings.Contains(e.Reason, "managed") {
				delegated = true
				continue
			}
			if e.Event == "remote" && e.Worker != "gust-msbuild" {
				t.Fatalf("unexpected worker: %s", e.Worker)
			}
			wire += e.Sent + e.Received + e.Tool
			r.events = append(r.events, e)
		}
		if wrapped && !delegated {
			t.Fatal("missing MSBuild boundary event")
		}
		if label != "broken" {
			for _, name := range []string{"obj/Debug/*/answer.o", "bin/Debug/*/libanswer.so", "bin/Debug/*/Mixed.dll", "bin/Debug/*/Mixed.pdb"} {
				files, err := filepath.Glob(filepath.Join(project, name))
				if err != nil || len(files) != 1 {
					t.Fatalf("missing output %s: %v", name, err)
				}
				r.files[name], err = os.ReadFile(files[0])
				must(err)
				if len(r.files[name]) == 0 {
					t.Fatalf("empty %s", name)
				}
			}
		}
		t.Logf("%s wrapped=%t wall=%v cpu=%v peak-KiB=%d wire=%d events=%+v", label, wrapped, wall, cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime(), cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss, wire, r.events)
		return r
	}
	pair := func(label, verb, placement string, options ...string) result {
		t.Helper()
		want := compile(label, verb, false, true, options...)
		got := compile(label, verb, true, true, options...)
		for name, data := range want.files {
			if !bytes.Equal(data, got.files[name]) {
				t.Fatalf("%s: %s differs from plain MSBuild", label, name)
			}
		}
		if got.output != want.output {
			t.Fatalf("%s mismatch: plain %q gust %q", label, want.output, got.output)
		}
		var placements []string
		for _, e := range got.events {
			if e.Command != "gcc" {
				t.Fatalf("unexpected compiler: %+v", e)
			}
			if e.Name == "answer.c" {
				placements = append(placements, e.Event)
			} else if e.Event != "local" || !strings.Contains(e.Reason, "link") {
				t.Fatalf("expected local link, got %+v", e)
			}
		}
		wantCount := 2
		if label == "broken" {
			wantCount = 1
		}
		if placement == "" {
			wantCount = 0
		}
		if len(got.events) != wantCount || !slices.Equal(placements, strings.Fields(placement)) {
			t.Fatalf("%s: expected %s, got %+v", label, placement, got.events)
		}
		return got
	}
	first := pair("first", "build", "remote")
	noop := compile("no-op", "build", true, false)
	if len(noop.events) != 0 || !maps.EqualFunc(first.files, noop.files, bytes.Equal) {
		t.Fatal("incremental target rerun")
	}
	pair("replay", "msbuild", "hit")
	edit := func(data string) { must(os.WriteFile(filepath.Join(project, "answer.h"), []byte(data), 0600)) }
	edit("#define VALUE 43\n")
	changed := pair("edit", "msbuild", "remote")
	if bytes.Equal(first.files["obj/Debug/*/answer.o"], changed.files["obj/Debug/*/answer.o"]) {
		t.Fatal("ignored changed header")
	}
	pair("absolute compiler", "build", "", "-p:NativeCompiler=/usr/bin/gcc")
	edit("#define VALUE 44\n")
	pair("outage", "msbuild", "local")
	if _, err := os.Stat(filepath.Join(root, "outage")); err != nil {
		t.Fatal("missing worker connection attempt")
	}
	edit("#error broken_header\n")
	pair("broken", "msbuild", "local")
}
