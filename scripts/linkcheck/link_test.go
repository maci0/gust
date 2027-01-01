//go:build linux

// Package linkcheck checks native ELF linkers using the installed drivers.
package linkcheck

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var (
	linkers = flag.String("linkers", "", "additional linkers to verify, e.g. lld,mold,wild")
	rawWild = flag.Bool("link-raw-wild", false, "also test the direct Wild DSO import known to differ on 0.11.0")
	gust    = flag.String("link-gust", "", "Gust executable for the driver route (default: invoke each linker directly)")
	drivers = flag.String("link-drivers", "gcc", "compiler families: gcc,clang")
	counts  = flag.String("link-sizes", "", "comma-separated counts of extra object inputs for paired timing")
	rounds  = flag.Int("link-rounds", 4, "rotate linker order this many times")
)

type suite struct {
	t            *testing.T
	dir, cc, cxx string
}

type sample struct {
	wall, cpu  time.Duration
	rss, bytes int64
}

func (s suite) run(setting, program string, args ...string) (sample, string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = s.dir
	cmd.Env = []string{"HOME=" + s.dir, "PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GUST_WORKERS=off",
		"GUST_CACHE_DIR=" + filepath.Join(s.dir, "cache"), "GUST_LINKER=" + setting, "CCACHE_DISABLE=1", "GUST_VIA="}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	if err := cmd.Run(); err != nil {
		s.t.Fatalf("%s %s: %v\n%s", program, setting, err, out.String())
	}
	return sample{wall: time.Since(start), cpu: cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime(), rss: int64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss)}, out.String()
}

func (s suite) compile(name, body, driver string, debug bool) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(body), 0600); err != nil {
		s.t.Fatal(err)
	}
	args := []string{"-fPIC", "-c", name, "-o", name + ".o"}
	if debug {
		args = append(args, "-g")
	}
	s.run("", driver, args...)
}

func (s suite) link(driver, name, output string, args ...string) sample {
	s.t.Helper()
	guard := ""
	if name == "wild" && slices.Contains(args, "-lbase") {
		guard = "Wild cannot preserve external library bindings"
	} else if name == "wild" && slices.Contains(args, "repeat.c.o") {
		guard = "Wild merges repeated object paths"
	}
	if guard != "" && *gust == "" && !*rawWild {
		s.t.Log(guard, "using the default driver, use -link-raw-wild to test Wild directly")
		name = "default"
	}
	program := driver
	args = append(args, "-Wl,-v,--build-id,-z,relro,-z,noexecstack", "-o", output)
	if name != "default" {
		switch {
		case *gust != "":
			program = *gust
			args = append([]string{"--local", "--trace=json", driver}, args...)
		case s.cc == "clang":
			path, err := exec.LookPath("ld." + name)
			if err != nil {
				s.t.Fatal(err)
			}
			args = append(args, "--ld-path="+path)
		default:
			args = append(args, "-fuse-ld="+name)
		}
	}
	path := filepath.Join(s.dir, output)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	r, log := s.run(name, program, args...)
	if name != "default" {
		var selected, banner, keptDefault bool
		for line := range strings.SplitSeq(log, "\n") {
			first, _, _ := strings.Cut(line, " ")
			banner = banner || strings.EqualFold(first, name)
			var e struct{ Event, Name, Reason string }
			if json.Unmarshal([]byte(line), &e) == nil && e.Event == "linker" {
				selected = selected || e.Name == name && e.Reason == "selected"
				keptDefault = keptDefault || e.Name == "default" && e.Reason == guard
			}
		}
		if guard != "" && *gust != "" {
			if !keptDefault || selected || banner {
				s.t.Fatalf("expected original linker for %s: %s", guard, log)
			}
		} else if !banner || *gust != "" && !selected {
			s.t.Fatalf("unconfirmed %s link of %s: %s", name, output, log)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		s.t.Fatalf("%s missing output %s: %v", name, output, err)
	}
	r.bytes = info.Size()
	return r
}

type contract struct {
	Names, Needed, Runpath, Symbols []string
	Interpreter                     string
	Stack                           elf.ProgFlag
}

func (s suite) inspect(name string) contract {
	s.t.Helper()
	f, err := elf.Open(filepath.Join(s.dir, name))
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	host := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
	if f.Machine != host || f.Class != elf.ELFCLASS64 || f.Type != elf.ET_DYN || f.Data != elf.ELFDATA2LSB {
		s.t.Fatalf("refusing unexpected %s ELF: %v", name, f.FileHeader)
	}
	var c contract
	var relro bool
	for _, p := range f.Progs {
		switch p.Type {
		case elf.PT_GNU_RELRO:
			relro = p.Memsz > 0
		case elf.PT_GNU_STACK:
			c.Stack = p.Flags
		case elf.PT_INTERP:
			b := make([]byte, p.Filesz)
			if _, err := p.ReadAt(b, 0); err != nil {
				s.t.Fatal(err)
			}
			c.Interpreter = strings.TrimSuffix(string(b), "\x00")
		}
	}
	if !relro || c.Stack == 0 || c.Stack&elf.PF_X != 0 || f.Section(".note.gnu.build-id") == nil || (name == "app") != (c.Interpreter != "") {
		s.t.Fatalf("%s lacks expected RELRO, NX stack, build ID or interpreter", name)
	}
	for tag, dest := range map[elf.DynTag]*[]string{elf.DT_SONAME: &c.Names, elf.DT_NEEDED: &c.Needed, elf.DT_RUNPATH: &c.Runpath} {
		*dest, err = f.DynString(tag)
		if err != nil {
			s.t.Fatal(err)
		}
	}
	syms, err := f.DynamicSymbols()
	if err != nil {
		s.t.Fatal(err)
	}
	for _, sym := range syms {
		if strings.HasPrefix(sym.Name, "probe_") {
			c.Symbols = append(c.Symbols, fmt.Sprintf("%s:%d:%d:%t:%s", sym.Name, sym.Info, sym.Other, sym.Section == elf.SHN_UNDEF, sym.Version))
		}
	}
	slices.Sort(c.Symbols)
	if len(c.Symbols) == 0 {
		s.t.Fatal("no application symbols in", name)
	}
	return c
}

func (s suite) fixture() {
	if err := os.WriteFile(filepath.Join(s.dir, "version.map"), []byte("GUST_1 { global: probe_tls; };\n"), 0600); err != nil {
		s.t.Fatal(err)
	}
	s.compile("base.c", `
#include <stdio.h>
__thread int probe_tls = 4;
__attribute__((weak)) int probe_weak(void) {return 7;}
__attribute__((constructor)) static void init(void) {puts("init");}
__attribute__((destructor)) static void fini(void) {puts("fini");}
`, s.cc, true)
	s.compile("throw.cpp", `extern "C" void probe_throw() { throw 31; }`, s.cxx, true)
	s.compile("unit.cpp", `
#include <stdio.h>
extern "C" {
extern __thread int probe_tls;
int probe_weak();
void probe_throw();
int member1();
int member2();
}
#include <stdlib.h>
extern "C" { int probe_count; }
int main(int argc, char **argv) {
    if (probe_count != (argc == 2 ? atoi(argv[1]) : 0)) return 3;
    try {probe_throw();} catch(int n) {
        printf("%d %d\n",n+probe_weak()+probe_tls++,member1()+member2());
        return probe_tls!=5;
    }
    return 2;
}
`, s.cxx, true)
	for _, part := range []string{"1", "2"} {
		if err := os.Mkdir(filepath.Join(s.dir, part), 0700); err != nil {
			s.t.Fatal(err)
		}
		s.compile(part+"/member.c", "int member"+part+"(void){return "+part+";}", s.cc, false)
	}
	s.run("", "ar", "rcs", "libparts.a", "1/member.c.o", "2/member.c.o")
}

func (s suite) verify(names []string) {
	s.compile("repeat.c", "extern int probe_count; __attribute__((constructor)) static void add(void){probe_count+=128;}", s.cc, false)
	var original []contract
	for _, name := range names {
		s.link(s.cc, name, "libbase.so", "-shared", "base.c.o", "-Wl,-soname,libbase.so,--version-script=version.map")
		s.link(s.cxx, name, "libthrow.so", "-shared", "throw.cpp.o", "-Wl,-soname,libthrow.so")
		s.link(s.cxx, name, "app", appArgs...)
		got := []contract{s.inspect("libbase.so"), s.inspect("libthrow.so"), s.inspect("app")}
		if original == nil {
			original = got
		} else if !reflect.DeepEqual(original, got) {
			s.t.Fatalf("%s changed the ELF contract\ndefault %+v\nactual  %+v", name, original, got)
		}
		s.execute(0)
		s.link(s.cxx, name, "app", "-pie", "-rdynamic", "unit.cpp.o", "base.c.o", "throw.cpp.o", "1/member.c.o", "2/member.c.o", "repeat.c.o", "repeat.c.o")
		s.inspect("app")
		s.execute(2)
		s.t.Logf("%s %s verified dynamic metadata, symbols and execution", s.cc, name)
	}
}

var appArgs = []string{"-pie", "unit.cpp.o", "-L.", "-Wl,--as-needed", "-lbase", "-lthrow", "-Wl,--whole-archive", "libparts.a", "-Wl,--no-whole-archive", "-Wl,-rpath,$ORIGIN"}

func (s suite) execute(objects int) {
	s.t.Helper()
	if _, out := s.run("", filepath.Join(s.dir, "app"), strconv.Itoa(objects*128)); out != "init\n42 3\nfini\n" {
		s.t.Fatalf("unexpected execution: %q", out)
	}
}

func (s suite) timeLinks(names []string, n int, debug bool) {
	var src strings.Builder
	for i := range 128 {
		fmt.Fprintf(&src, "static int f%d(int x){return x+%d;} static __attribute__((used)) int (*p%d)(int)=f%d;\n", i, i, i, i)
	}
	// Root the entire payload. A linker may otherwise discard unused local
	// functions and quietly turn the largest fixture into a tiny executable.
	src.WriteString("extern int probe_count; __attribute__((constructor)) static void consume(void){\n")
	for i := range 128 {
		fmt.Fprintf(&src, "probe_count += p%d(1) == %d;\n", i, i+1)
	}
	src.WriteString("}\n")
	s.compile("extra.c", src.String(), s.cc, debug)
	args := []string{"-pie", "-rdynamic", "unit.cpp.o", "base.c.o", "throw.cpp.o", "1/member.c.o", "2/member.c.o"}
	for i := range n {
		// Wild 0.11.0 deduplicates repeated input names. Distinct names
		// and the exact constructor count above ensure equal work.
		input := fmt.Sprintf("part-%d.o", i)
		path := filepath.Join(s.dir, input)
		if err := os.Link(filepath.Join(s.dir, "extra.c.o"), path); err != nil {
			s.t.Fatal(err)
		}
		args = append(args, input)
	}
	measurements := make(map[string][]sample)
	var original contract
	for i := range *rounds {
		for j := range names {
			name := names[(i+j)%len(names)]
			v := s.link(s.cxx, name, "app", args...)
			got := s.inspect("app")
			if i == 0 && j == 0 {
				original = got
			} else if !reflect.DeepEqual(original, got) {
				s.t.Fatalf("%s changed the executable contract: want %+v got %+v", name, original, got)
			}
			s.execute(n)
			measurements[name] = append(measurements[name], v)
		}
	}
	for _, input := range args[len(args)-n:] {
		if err := os.Remove(filepath.Join(s.dir, input)); err != nil {
			s.t.Fatal(err)
		}
	}
	for _, name := range names {
		values := measurements[name]
		mid := func(f func(sample) int64) int64 {
			var list []int64
			for _, v := range values {
				list = append(list, f(v))
			}
			slices.Sort(list)
			return (list[(len(list)-1)/2] + list[len(list)/2]) / 2
		}
		s.t.Logf("%-7s %-8s objects=%4d debug=%t wall_us=%d cpu_us=%d peak_KiB=%d bytes=%d", s.cxx, name, n, debug,
			mid(func(v sample) int64 { return v.wall.Microseconds() }), mid(func(v sample) int64 { return v.cpu.Microseconds() }),
			mid(func(v sample) int64 { return v.rss }), mid(func(v sample) int64 { return v.bytes }))
	}
}

func TestNativeLinks(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("Linux x86-64 or AArch64")
	}
	if *gust != "" && !filepath.IsAbs(*gust) {
		t.Fatal("-link-gust must be absolute")
	}
	if *rounds < 1 || *rounds > 100 {
		t.Fatal("expected 1 to 100 rounds")
	}
	names := []string{"default"}
	if *linkers != "" {
		for name := range strings.SplitSeq(*linkers, ",") {
			if !slices.Contains([]string{"lld", "mold", "wild"}, name) || slices.Contains(names, name) {
				t.Fatal("invalid or duplicate linker", name)
			}
			names = append(names, name)
		}
	}
	for cc := range strings.SplitSeq(*drivers, ",") {
		t.Run(cc, func(t *testing.T) {
			cxx := map[string]string{"gcc": "g++", "clang": "clang++"}[cc]
			if cxx == "" {
				t.Fatal("unsupported driver", cc)
			}
			for _, tool := range []string{cc, cxx, "ar"} {
				if _, err := exec.LookPath(tool); err != nil {
					if *linkers == "" && *counts == "" {
						t.Skip(err)
					}
					t.Fatal(err)
				}
			}
			s := suite{t, t.TempDir(), cc, cxx}
			s.fixture()
			s.verify(names)
			if *counts != "" {
				for count := range strings.SplitSeq(*counts, ",") {
					n, err := strconv.Atoi(count)
					if err != nil || n < 1 || n > 2048 {
						t.Fatal("expected 1 to 2048 extra objects")
					}
					for _, debug := range []bool{false, true} {
						s.timeLinks(names, n, debug)
					}
				}
			}
		})
	}
}
