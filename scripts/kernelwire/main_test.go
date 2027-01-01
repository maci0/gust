package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Linux clean drops the host objects made by defconfig. Model that behavior
// with a tiny tree and replace only the costly worker measurement.
func TestKernelCheckRestoresConfigObjects(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux kernel build fixture")
	}
	root := t.TempDir()
	script, err := filepath.Abs("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("Makefile", `defconfig:
	echo config > .config
	echo host > conf.o
vmlinux:
	pwd > vmlinux
	cp vmlinux vmlinux.o
	cp vmlinux System.map
clean:
	rm -f *.o vmlinux System.map
`)
	write("go", `#!/bin/sh
set -eu
test "$1" = run && test "$2" = ./scripts/kernelwire || exit 2
if test "$3" = -audit; then exit 0; fi
test "$3" = -tree
make -C "$4" vmlinux
`)
	tar := exec.CommandContext(t.Context(), "tar", "-cf", "fixture.tar", "./Makefile")
	tar.Dir = root
	if out, err := tar.CombinedOutput(); err != nil {
		t.Fatalf("archive: %v\n%s", err, out)
	}
	cmd := exec.CommandContext(t.Context(), "bash", script, "fixture.tar")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+root+":/usr/bin:/bin")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("inventory mismatch: %v\n%s", err, out)
	}
	t.Run("same-path live reference", func(t *testing.T) {
		if _, err := exec.LookPath("jq"); err != nil {
			t.Skip("live audit requires jq")
		}
		write("workers.json", `{"workers":["gust-fixture"]}`)
		write("gust", `#!/bin/sh
set -eu
test "$*" = "--trace=json make vmlinux"
test ! -e vmlinux
test -e conf.o
make vmlinux
awk 'BEGIN {for(i=0;i<1000;i++) print "{\"event\":\"remote\",\"command\":\"gcc\",\"worker\":\"gust-fixture\",\"input_bytes\":1,\"output_bytes\":1}"}' >&2
`)
		live := filepath.Join(filepath.Dir(script), "live.sh")
		cmd := exec.CommandContext(t.Context(), "bash", live, "--live", "./gust", "fixture.tar")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GUST_CONFIG="+root+"/workers.json")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("live comparison: %v\n%s", err, out)
		}
	})
}

func TestLiveKernelAudit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux kernel build fixture")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("live audit requires jq")
	}
	root := t.TempDir()
	for _, dir := range []string{"tree", "ref"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"vmlinux", "vmlinux.o", "System.map", ".config"} {
		write("tree/"+name, name)
		write("ref/"+name, name)
	}
	write("ref/objects.sha256", fmt.Sprintf("%x  ./vmlinux.o\n", sha256.Sum256([]byte("vmlinux.o"))))
	write("workers.json", `{"workers":["gust-first","gust-second"]}`)
	action := `{"event":"remote","worker":"gust-first","command":"gcc","input_bytes":100,"output_bytes":42}` + "\n"
	good := strings.Repeat(action, 999) + strings.Replace(action, "gust-first", "gust-second", 1)
	check := func(trace string, pass bool) {
		t.Helper()
		write("trace.log", trace)
		cmd := exec.CommandContext(t.Context(), "bash", "live.sh", "--verify", root, root+"/workers.json")
		if out, err := cmd.CombinedOutput(); (err == nil) != pass {
			t.Fatalf("expected pass=%t, got %v: %s", pass, err, out)
		}
	}
	check(good, true)
	check(strings.Repeat(action, 1000), false)
	check(good+`{"event":"local","name":"unexpected.c"}`, false)
	check(good+`{"event":"unavailable"}`, false)
	write("tree/extra.o", "extra")
	check(good, false)
}

func TestColdWireAccounting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-1")
	record := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	remote := `{"event":"remote","worker":"gust-kernel-fixture","command":"gcc","key":"` + strings.Repeat("e", 64) + `","input_bytes":9900,"output_bytes":100,"wire_sent_bytes":30,"wire_received_bytes":20}`
	record(`{"Sent":68,"Received":30,"Diagnostics":2}`)
	r, err := summarize(strings.NewReader("compiler message\n"+remote+"\n"+`{"event":"local","name":"asm.S"}`), dir)
	if err != nil || r.Reduction != 99 || !r.meetsGoal() || r.Actions != 1 || r.ActionSent != 30 || r.ActionReceived != 20 {
		t.Fatalf("%+v: %v", r, err)
	}
	r.Diagnostics++
	if r.meetsGoal() {
		t.Fatal("accepted one byte above the budget")
	}
	for _, bad := range []string{
		`{"event":"hit"}`, `{"event":"retry"}`, `{"event":"local","reason":"worker gust-kernel-fixture: failed"}`,
		strings.Replace(remote, "{", `{"cached":true,`, 1),
		strings.Replace(remote, worker, "unexpected", 1),
		strings.Replace(remote, "input_bytes", "other", 1),
	} {
		if _, err := summarize(strings.NewReader(remote+"\n"+bad), dir); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	for _, broken := range []string{"", `{"Sent":29,"Received":30}`, `{"Sent":40,"Received":19}`} {
		record(broken)
		if _, err := summarize(strings.NewReader(remote), dir); err == nil {
			t.Fatal("accepted incomplete stream")
		}
	}
}
