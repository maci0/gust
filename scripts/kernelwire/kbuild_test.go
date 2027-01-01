package main

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKbuildComparison(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux Kbuild fixture")
	}
	script, err := filepath.Abs("check.sh")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "scripts"), 0700); err != nil {
		t.Fatal(err)
	}
	write("scripts/config", "#!/bin/sh\necho CONFIG_TEST_BITMAP=m >>\"$2\"\n")
	write("Makefile", `out = $(if $(O),$(O),.)
driver = $(if $(LLVM),clang,gcc)
ifneq ($(HOSTCC),/usr/bin/$(driver))
$(error unexpected host compiler)
endif
ifneq ($(ARCH),$(if $(filter aarch64-linux-gnu-,$(CROSS_COMPILE)),arm64,x86_64))
$(error unexpected target)
endif
tinyconfig:
	echo $(driver) > $(out)/.config
	echo $(ARCH) >> $(out)/.config
	echo host > $(out)/conf.o
olddefconfig:
	grep CONFIG_TEST_BITMAP=m $(out)/.config
vmlinux:
	test -f $(out)/conf.o
	if ! test -f $(out)/vmlinux; then for file in vmlinux vmlinux.o System.map; do echo $(driver) > $(out)/$$file; done; fi
modules: vmlinux
	mkdir -p $(out)/lib
	echo lib/test_bitmap.o > $(out)/modules.order
	if ! test -f $(out)/lib/test_bitmap.ko; then echo module > $(out)/lib/test_bitmap.ko; fi
clean:
	cd $(out) && rm -f *.o vmlinux System.map modules.order lib/*.ko
`)
	write("go", `#!/bin/sh
set -eu
if test "$1" = build; then touch "$3"; exit 0; fi
test "$1" = run && test "$3" = -kbuild && test "$4" = "$(head -1 "$6/.config")" &&
    test "$9" = -arch && test "${10}" = "$(sed -n 2p "$6/.config")"
`)
	write("gust", `#!/bin/sh
set -eu
test "$1" = --trace=json
shift
test "$GUST_WORKERS" = gust-kernel-fixture
test "$KBUILD_BUILD_USER" = gust
test "$SOURCE_DATE_EPOCH" = 0
exec "$@"
`)
	archive := exec.CommandContext(t.Context(), "tar", "-cf", "fixture.tar", "./Makefile", "./scripts")
	archive.Dir = root
	if out, err := archive.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	t.Setenv("KERNEL_ARCH", "")
	t.Setenv("KERNEL_CROSS_COMPILE", "")
	t.Setenv("KERNEL_TOOLS", "")
	for _, tc := range []struct {
		driver, layout, jobs string
		success              bool
	}{{"gcc", "in", "2", true}, {"clang", "out", "2", true}, {"gcc", "out", "0", false}, {"gcc", "other", "2", false}, {"other", "in", "2", false}} {
		cmd := exec.CommandContext(t.Context(), "bash", script, "--kbuild", tc.driver, tc.layout, "./gust", "fixture.tar")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PATH="+root+":/usr/bin:/bin", "KERNEL_JOBS="+tc.jobs)
		if out, err := cmd.CombinedOutput(); (err == nil) != tc.success {
			t.Fatalf("%+v: %v %s", tc, err, out)
		}
	}
	t.Setenv("KERNEL_ARCH", "arm64")
	t.Setenv("KERNEL_CROSS_COMPILE", "aarch64-linux-gnu-")
	invoke := func(ok bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "bash", append([]string{script}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "PATH="+root+":/usr/bin:/bin", "KERNEL_JOBS=2")
		out, err := cmd.CombinedOutput()
		if (err == nil) != ok {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return string(out)
	}
	invoke(false, "--kbuild", "clang", "out", "./gust", "fixture.tar")
	log := invoke(true, "--kbuild", "gcc", "out", "./gust", "fixture.tar")
	path, _, _ := strings.Cut(strings.TrimPrefix(log, "Build logs and artifacts in "), "\n")
	t.Setenv("KERNEL_ARCH", "x86_64")
	invoke(false, "--verify-kbuild", "gcc", path)
	t.Setenv("KERNEL_ARCH", "")
	t.Setenv("KERNEL_CROSS_COMPILE", "")
	invoke(true, "--verify-kbuild", "gcc", path)
	if err := os.WriteFile(filepath.Join(path, "tree/lib/test_bitmap.ko"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	invoke(false, "--verify-kbuild", "gcc", path)
}

func TestKbuildPlacement(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	t.Setenv("KERNELWIRE_FIXTURE", "")
	previous, argv := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine, os.Args = previous, argv })
	os.Args = []string{"kernelwire", "-kbuild", "clang", "-tree", tree, "-out", root}
	runAudit := func(want string) {
		t.Helper()
		flag.CommandLine = flag.NewFlagSet("kernelwire", flag.ContinueOnError)
		err := run()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("audit wanted %q, got %v", want, err)
		}
	}
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if auditKbuild(tree, root, "other", "x86_64") == nil || auditKbuild(tree, root, "clang", "arm64") == nil {
		t.Fatal("accepted another compiler")
	}
	runAudit("vmlinux")
	write("tree/vmlinux", kernelHeader(elf.EM_AARCH64))
	runAudit("ELF identity")
	write("tree/vmlinux", kernelHeader(elf.EM_X86_64))
	write("tree/lib/test_bitmap.ko", kernelHeader(elf.EM_X86_64))
	runAudit("ELF identity")
	module := []byte(kernelHeader(elf.EM_X86_64))
	binary.LittleEndian.PutUint16(module[16:], uint16(elf.ET_REL))
	write("tree/lib/test_bitmap.ko", string(module))
	runAudit("build.log")
	remote := func(name string) string {
		return fmt.Sprintf(`{"event":"remote","worker":"gust-kernel-fixture","command":"clang","name":"%s","key":"%x","input_bytes":9900,"output_bytes":100,"wire_sent_bytes":30,"wire_received_bytes":20}`+"\n", name, sha256.Sum256([]byte(name)))
	}
	const embed = `{"event":"local","command":"clang","name":"rmpiggy.S","reason":"rmpiggy.S reads files that Clang does not report"}` + "\n"
	const log = "  HOSTCC  conf.o\n  CC kernel/bounds.s\n  CC [M] lib/test_bitmap.o\n  AS  realmode.o\n  AS entry.o\n"
	const probe = `{"event":"local","command":"clang","reason":"compiler query"}`
	trace := remote("test_bitmap.c") + remote("entry.S") + embed
	write("build.log", log)
	write("build.trace", trace)
	write("streams/session-1", `{"Sent":400,"Received":300,"Diagnostics":1}`)
	write("noop.log", "  GEN Makefile\n")
	for _, bad := range []string{"", "{", remote("entry.S"), embed, `{"event":"hit"}`, `{"event":"local"}`,
		`{"event":"local","command":"clang"}`, `{"event":"local","command":"gcc","reason":"compiler query"}`} {
		write("noop.trace", bad)
		runAudit("no-op")
	}
	write("noop.trace", probe)
	for _, line := range []string{"CC [M] lib/test_bitmap.o", "CC kernel/bounds.s", "CC arch/x86/kernel/asm-offsets.s", "AS startup.s", "HOSTCC tools/helper"} {
		write("noop.log", "  "+line+"\n")
		runAudit("no-op compilation")
	}
	write("noop.log", "  GEN Makefile\n")
	runAudit(".test_bitmap.o.cmd")
	saved := func(object, source, driver string) {
		dir, name := filepath.Split(object)
		write("tree/"+dir+"."+name+".cmd", "savedcmd_"+object+" := "+driver+" -c -o "+object+" "+source+"\n\nsource_"+object+" := "+source+"\n")
	}
	saved("lib/test_bitmap.o", "src/test_bitmap.c", "gcc")
	runAudit("driver")
	saved("lib/test_bitmap.o", "src/test_bitmap.c", "clang")
	saved("realmode.o", "rmpiggy.S", "clang")
	saved("entry.o", "entry.S", "clang")
	objtool := filepath.Join(tree, "tools/objtool/check.o")
	write("build.log", log+"  CC "+objtool+"\n")
	write("tree/tools/objtool/.check.o.cmd", "cmd_"+objtool+" := /usr/bin/clang -c check.c\n")
	runAudit("")
	write("tree/tools/objtool/.check.o.cmd", "cmd_"+objtool+" := clang -c check.c\n")
	runAudit("driver")
	write("build.log", log)
	runAudit("")
	for _, extra := range []string{"  AS entry.o\n", "  CC ../escape.o\n"} {
		write("build.log", log+extra)
		runAudit("unexpected Kbuild object")
	}
	write("build.log", log)
	for _, bad := range []struct{ trace, error string }{
		{strings.Replace(trace, "clang", "gcc", 1), "invalid cold"},
		{trace + remote("entry.S"), "repeated action"},
		{strings.Replace(trace, "rmpiggy.S reads", "other.S reads", 1), "unexpected local"},
		{remote("test_bitmap.c"), "expected C, assembly"},
		{trace + embed, "unexpected local"},
		{trace + remote("surplus.c"), "unexpected source"},
		{strings.Replace(trace, "entry.S", "another.S", 1), "Kbuild compiled entry.S"},
	} {
		write("build.trace", bad.trace)
		runAudit(bad.error)
	}
	os.Args = []string{"kernelwire", "-kbuild", "gcc", "-tree", tree, "-out", root, "-arch", "arm64"}
	runAudit("ELF identity")
	write("tree/vmlinux", kernelHeader(elf.EM_AARCH64))
	runAudit("ELF identity")
	binary.LittleEndian.PutUint16(module[18:], uint16(elf.EM_AARCH64))
	write("tree/lib/test_bitmap.ko", string(module))
	write("noop.trace", strings.ReplaceAll(probe, "clang", "gcc"))
	runAudit("driver")
	saved("lib/test_bitmap.o", "src/test_bitmap.c", "aarch64-linux-gnu-gcc")
	saved("entry.o", "entry.S", "aarch64-linux-gnu-gcc")
	saved("vdso-wrap.o", "vdso-wrap.S", "aarch64-linux-gnu-gcc")
	write("build.log", strings.Replace(log, "realmode.o", "vdso-wrap.o", 1))
	arm := strings.NewReplacer("clang", "gcc", "Clang", "GCC").Replace(trace)
	write("build.trace", arm)
	runAudit("unexpected local")
	saved("empty_root.dtb.o", "empty_root.dtb.S", "aarch64-linux-gnu-gcc")
	write("build.log", strings.Replace(log, "  AS  realmode.o", "  AS vdso-wrap.o\n  AS empty_root.dtb.o", 1))
	arm = strings.ReplaceAll(arm, "rmpiggy.S", "vdso-wrap.S")
	local := strings.NewReplacer("clang", "gcc", "Clang", "GCC", "rmpiggy.S", "vdso-wrap.S").Replace(embed)
	write("build.trace", arm+local)
	runAudit("unexpected local")
	write("build.trace", arm+strings.ReplaceAll(local, "vdso-wrap.S", "empty_root.dtb.S"))
	runAudit("")
}
