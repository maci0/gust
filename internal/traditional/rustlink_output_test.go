package traditional

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gust/internal/linker"
)

func TestRustLinkVersions(t *testing.T) {
	deps := []elf.DynamicVersionNeed{{Name: "libc.so.6", Needs: []elf.DynamicVersionDep{{Dep: "GLIBC_2.39"}}}}
	sym := elf.Symbol{Library: "libc.so.6", Version: "GLIBC_2.39", Info: elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC)}
	data := make([]byte, 24*1025)
	rel := &elf.Section{SectionHeader: elf.SectionHeader{Type: elf.SHT_RELA, Flags: elf.SHF_ALLOC, Entsize: 24, Size: uint64(len(data))}, ReaderAt: bytes.NewReader(data)}
	sections := []*elf.Section{{SectionHeader: elf.SectionHeader{Type: elf.SHT_DYNSYM}}, rel}
	check := func(want string) {
		t.Helper()
		err := checkRustVersions(sections, []elf.Symbol{sym}, deps)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	index := data[len(data)-12:]
	check("unused")
	binary.LittleEndian.PutUint32(index, 1)
	check("")
	sym.Info = elf.ST_INFO(elf.STB_WEAK, elf.STT_FUNC)
	check("strong")
	deps[0].Needs[0].Flags = elf.VER_FLG_WEAK
	check("")
	sym.Library = "another.so"
	check("unused")
	binary.LittleEndian.PutUint32(index, 2)
	check("symbol index")
	rel.Size += 24
	check("cannot read")
	rel.Link = 2
	check("unexpected")
	tls := elf.Symbol{Name: "__tls_get_addr", Library: "ld-linux-x86-64.so.2", Version: "GLIBC_2.3"}
	if err := checkRustVersions(nil, []elf.Symbol{tls}, []elf.DynamicVersionNeed{{Name: tls.Library, Needs: []elf.DynamicVersionDep{{Dep: tls.Version}}}}); err != nil {
		t.Fatal(err)
	}
}

func TestRustLinkOutput(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux x86-64 ELF")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	ctx := t.Context()
	for _, out := range []string{dir, "missing/path"} {
		if _, ok := runRustCandidate(ctx, "/missing", []string{"-o", out}, linker.Options{}); ok {
			t.Fatal("unsafe path", out)
		}
	}
	if err := os.WriteFile("original", []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishRustOutput(ctx, "missing", "original"); err == nil {
		t.Fatal("accepted missing output")
	}
	driver, err := exec.LookPath("cc")
	if err != nil {
		t.Skip(err)
	}
	const source = "extern int puts(const char *); int main(void) { return puts(\"ok\") < 0; }"
	build := func(out string, flags ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, driver, append(flags, "-x", "c", "-", "-o", out)...)
		cmd.Stdin = strings.NewReader("int main(void) { return 0; }")
		if out == "staged" {
			cmd.Stdin = strings.NewReader(source)
		}
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", out, err, data)
		}
	}
	build("object", "-c")
	build("static", "-static", "-nostdlib", "-Wl,-e,main")
	build("unversioned", "-shared", "-nostdlib", "-fPIC")
	for _, input := range []string{"object", "static", "unversioned"} {
		if err := verifyRustOutput(input); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	build("staged")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := publishRustOutput(canceled, "staged", "original"); err == nil {
		t.Fatal("published after cancellation")
	}
	if data, err := os.ReadFile("original"); err != nil || string(data) != "keep" {
		t.Fatal("damaged existing output")
	}
	if err := publishRustOutput(ctx, "staged", "original"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_CACHE_DIR", t.TempDir())
	if _, err := linker.Probe(ctx, driver, "lld"); err != nil {
		t.Skip(err)
	}
	t.Setenv("GUST_LINKER", "lld")
	if err := os.WriteFile("main.c", []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var trace bytes.Buffer
	args := []string{"main.c", "-o", "program"}
	opts := linker.Options{Rust: true, Trace: true, TraceWriter: &trace, Original: []string{"missing.c", "-o", "program"}}
	if code, handled := runRustCandidate(ctx, driver, args, opts); !handled || code != 0 || !strings.Contains(trace.String(), "selected") {
		t.Fatal(code, handled, trace.String())
	}
	if files, _ := filepath.Glob(".gust-link-*"); len(files) != 0 {
		t.Fatal("staging leftovers", files)
	}
}
