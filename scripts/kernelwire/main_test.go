package main

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A minimal ELF header for readelf. None of the fixture outputs are run.
func kernelHeader(machine elf.Machine) string {
	var h [64]byte
	copy(h[:], "\x7fELF\x02\x01\x01")
	binary.LittleEndian.PutUint16(h[16:], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(h[18:], uint16(machine))
	binary.LittleEndian.PutUint32(h[20:], 1)
	binary.LittleEndian.PutUint16(h[52:], uint16(len(h)))
	return string(h[:])
}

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
	t.Setenv("KERNEL_ARCH", "")
	t.Setenv("KERNEL_CROSS_COMPILE", "")
	write("image", kernelHeader(elf.EM_X86_64))
	write("Makefile", `defconfig:
	echo config > .config
	echo host > conf.o
vmlinux:
	cp image vmlinux
	pwd >> vmlinux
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
	tar := exec.CommandContext(t.Context(), "tar", "-cf", "fixture.tar", "./Makefile", "./image")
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
	t.Run("cross comparison remembers the prepared target", func(t *testing.T) {
		if _, err := exec.LookPath("jq"); err != nil {
			t.Skip("live audit requires jq")
		}
		write("image", kernelHeader(elf.EM_AARCH64))
		write("workers.json", `{"workers":["gust-fixture"]}`)
		write("gust", `#!/bin/sh
set -eu
test "$*" = "--trace=json make ARCH=arm64 CROSS_COMPILE=aarch64-linux-gnu- HOSTCC=/usr/bin/gcc vmlinux"
make vmlinux
echo '  CC  a.o'
echo '{"event":"remote","command":"gcc","name":"a.c","worker":"gust-fixture","input_bytes":1,"output_bytes":1}' >&2
awk 'BEGIN {for(i=0;i<999;i++) print "{\"event\":\"remote\",\"name\":\"b.S\",\"command\":\"gcc\",\"worker\":\"gust-fixture\",\"input_bytes\":1,\"output_bytes\":1}"}' >&2
`)
		archive := exec.CommandContext(t.Context(), "tar", "-cf", "arm.tar", "./Makefile", "./image")
		archive.Dir = root
		if out, err := archive.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		prepare := func(arch, prefix string) ([]byte, error) {
			cmd := exec.CommandContext(t.Context(), "bash", script, "--prepare", "arm.tar")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "KERNEL_ARCH="+arch, "KERNEL_CROSS_COMPILE="+prefix)
			return cmd.Output()
		}
		for _, pair := range [][2]string{{"", "aarch64-linux-gnu-"}, {"arm64", ""}, {"arm64", "other-"}} {
			if _, err := prepare(pair[0], pair[1]); err == nil {
				t.Fatal("accepted incomplete or unsupported cross selection", pair)
			}
		}
		path, err := prepare("arm64", "aarch64-linux-gnu-")
		if err != nil {
			t.Fatal(err)
		}
		prepared := strings.TrimSpace(string(path))
		if data, err := os.ReadFile(filepath.Join(prepared, "ref", "target")); err != nil || string(data) != "arm64\n" {
			t.Fatalf("saved target %q: %v", data, err)
		}
		live := filepath.Join(filepath.Dir(script), "live.sh")
		for _, want := range []bool{true, false} {
			cmd := exec.CommandContext(t.Context(), "bash", live, "--compare", "./gust", prepared)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GUST_CONFIG="+root+"/workers.json")
			out, err := cmd.CombinedOutput()
			if (err == nil) != want || !want && !strings.Contains(string(out), "already written") {
				t.Fatalf("compare expected success=%t: %v: %s", want, err, out)
			}
		}
	})
}

func TestLiveKernelAudit(t *testing.T) {
	t.Setenv("KERNEL_ARCH", "")
	t.Setenv("KERNEL_CROSS_COMPILE", "")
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
	for _, name := range []string{"vmlinux.o", "System.map", ".config"} {
		write("tree/"+name, name)
		write("ref/"+name, name)
	}
	image := func(machine elf.Machine) {
		write("tree/vmlinux", kernelHeader(machine))
		write("ref/vmlinux", kernelHeader(machine))
	}
	image(elf.EM_X86_64)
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
	t.Setenv("KERNEL_ARCH", "arm64")
	t.Setenv("KERNEL_CROSS_COMPILE", "aarch64-linux-gnu-")
	check(good, false)
	t.Setenv("KERNEL_ARCH", "")
	t.Setenv("KERNEL_CROSS_COMPILE", "")
	image(elf.EM_AARCH64)
	c := strings.Replace(good, `"event":"remote"`, `"event":"remote","name":"a.c"`, 1)
	write("build.log", "  CC  a.o\n")
	check(c, true) // legacy cross runs carry no target file
	write("ref/target", "x86_64\n")
	check(c, false)
	write("ref/target", "arm64\n")
	check(c, true)
	check(good, false)
	write("build.log", "  AS  b.o\n")
	check(strings.ReplaceAll(good, `"event":"remote"`, `"event":"remote","name":"b.S"`), false)
	write("build.log", "  CC  a.o\n  CC  kernel/configs.o\n")
	check(c, false)
	embed := `{"event":"local","command":"gcc","name":"configs.c","reason":"configs.c reads files that GCC does not report"}` + "\n"
	check(c+embed, true)
	check(c+strings.Replace(embed, "reads files", "unexpected", 1), false)
	write("build.log", "  CC  a.o\n  CC  configs.o\n  CC  another.o\n")
	check(c+embed+embed, false)
	image(elf.EM_RISCV)
	check(c, false)
	image(elf.EM_X86_64)
	write("ref/target", "x86_64\n")
	check(good, true)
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
