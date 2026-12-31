// Command cppcheck reproduces information loss at the C preprocessor boundary.
// It only builds synthetic, relocatable objects. No object is executed.
package main

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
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
  go run ./scripts/cppcheck [options]

OPTIONS
  --family NAME     Run all, gcc or clang (default all)
  --gcc PATH        GNU C driver (gcc)
  --gxx PATH        GNU C++ driver (g++)
  --clang PATH      Clang C driver (clang)
  --clangxx PATH    Clang C++ driver (clang++)
  --gust PATH       Run the offline worker checks with this Gust executable
  --part NAME       With --gust, run all, projects or nested (default all)

EXAMPLES
  scripts/headless.sh go run ./scripts/cppcheck                 All pairs
  scripts/headless.sh go run ./scripts/cppcheck --family clang  Clang only
  scripts/headless.sh go run ./scripts/cppcheck --gust bin/gust   CMake projects on a local stand-in worker
`

type probe struct {
	driver, name   string
	template, a, b string
	warning        string
}

const (
	macro = `#define TWICE(x) ++(x); ++(x)
int probe(int x){ if(x) TOKEN return x; }
`
	documentation = `/// @param TOKEN A value.
int probe(int x){ return x; }
`
	builtin = `#define TOKEN unsigned int
TOKEN probe_column = __builtin_COLUMN();
`
	location = `#include <source_location>
#define TOKEN unsigned int
TOKEN probe_column = std::source_location::current().column();
`
)

var probes = []probe{
	{"gcc", "macro statements", macro, "TWICE(x);", "++(x); ++(x);", "multistatement-macros"},
	{"g++", "source location", location, "RET", "RETURN_TYPE", ""},
	{"clang", "documentation", documentation, "typo", "x", "documentation"},
	{"clang", "builtin column", builtin, "RET", "RETURN_TYPE", ""},
	{"clang++", "source location", location, "RET", "RETURN_TYPE", ""},
}

// Read the actual initialized integer, avoiding path and symbol-table noise
// that could make two equivalent objects look different in a whole-file diff.
func column(obj *elf.File) (uint32, error) {
	syms, err := obj.Symbols()
	if err != nil {
		return 0, err
	}
	for _, sym := range syms {
		if sym.Name != "probe_column" || sym.Size != 4 || elf.ST_TYPE(sym.Info) != elf.STT_OBJECT || int(sym.Section) >= len(obj.Sections) {
			continue
		}
		section, err := obj.Sections[sym.Section].Data()
		if err != nil {
			return 0, err
		}
		if sym.Value <= uint64(len(section)) && len(section[sym.Value:]) >= 4 {
			return obj.ByteOrder.Uint32(section[sym.Value:]), nil
		}
	}
	return 0, errors.New("expected a 32-bit initialized probe_column in an ELF object")
}

func hasDiagnostic(messages, warning string) bool {
	for line := range strings.SplitSeq(messages, "\n") {
		if strings.Contains(line, "error:") && (strings.Contains(line, "[-Werror="+warning+"]") ||
			strings.Contains(line, "[-Werror,-W"+warning+"]")) {
			return true
		}
	}
	return false
}

func invoke(dir, compiler, expectedWarning string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, compiler, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + filepath.Dir(compiler) + ":/usr/bin:/bin",
		"HOME=" + dir, "TMPDIR=" + dir, "LC_ALL=C", "SOURCE_DATE_EPOCH=1600000000",
	}
	var messages bytes.Buffer
	cmd.Stderr = &messages
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if expectedWarning != "" {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && hasDiagnostic(messages.String(), expectedWarning) {
			return nil, nil
		}
		if err == nil {
			return nil, fmt.Errorf("expected a -W%s rejection, but the compiler succeeded", expectedWarning)
		}
		return nil, fmt.Errorf("expected a -W%s rejection, got %v %.500s", expectedWarning, err, messages.String())
	}
	if err != nil {
		return nil, fmt.Errorf("%w %.500s", err, messages.String())
	}
	if messages.Len() != 0 {
		return nil, fmt.Errorf("unexpected compiler diagnostics %.500s", messages.String())
	}
	return out, nil
}

type result struct {
	preprocessed, isolated []byte
	native, worker         string
}

func observe(dir, compiler string, p probe, token, warning string) (result, error) {
	var r result
	launcher, worker := filepath.Join(dir, "launcher"), filepath.Join(dir, "worker")
	for _, path := range []string{launcher, worker} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return r, err
		}
	}
	src, pp, std := "unit.c", "unit.i", "-std=c17"
	if strings.HasSuffix(p.driver, "++") {
		src, pp, std = "unit.cpp", "unit.ii", "-std=c++20"
	}
	args := []string{std, "-O2", "-Werror"}
	if p.warning != "" {
		args = append(args, "-W"+p.warning)
	}
	if err := os.WriteFile(filepath.Join(launcher, src), []byte(strings.ReplaceAll(p.template, "TOKEN", token)), 0600); err != nil {
		return r, err
	}
	var err error
	r.preprocessed, err = invoke(launcher, compiler, "", append(args, "-E", src)...)
	if err != nil {
		return r, fmt.Errorf("preprocessing: %w", err)
	}
	if err := os.WriteFile(filepath.Join(worker, pp), r.preprocessed, 0600); err != nil {
		return r, err
	}

	compile := func(path, input, expected string) (string, []byte, error) {
		if _, err := invoke(path, compiler, expected, append(args, "-c", input, "-o", "unit.o")...); err != nil {
			return "", nil, err
		}
		if expected != "" {
			return "rejected", nil, nil
		}
		data, err := os.ReadFile(filepath.Join(path, "unit.o"))
		if err != nil {
			return "", nil, err
		}
		obj, err := elf.NewFile(bytes.NewReader(data))
		if err != nil || obj.Type != elf.ET_REL {
			return "", nil, errors.New("expected a relocatable ELF object, use a Linux-targeting compiler")
		}
		if p.warning != "" {
			return "accepted", data, nil
		}
		n, err := column(obj)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprint(n), data, nil
	}
	r.native, _, err = compile(launcher, src, warning)
	if err != nil {
		return r, fmt.Errorf("direct compile: %w", err)
	}
	r.worker, r.isolated, err = compile(worker, pp, "")
	if err != nil {
		return r, fmt.Errorf("isolated compile: %w", err)
	}
	return r, nil
}

func compare(a, b result) error {
	switch {
	case len(a.preprocessed) == 0 || !bytes.Equal(a.preprocessed, b.preprocessed):
		return errors.New("preprocessed inputs differ or are empty")
	case len(a.isolated) == 0 || !bytes.Equal(a.isolated, b.isolated) || a.worker != b.worker:
		return errors.New("isolated builds produced different or empty objects")
	case a.native == b.native:
		return fmt.Errorf("direct outcomes unexpectedly matched (%s)", a.native)
	}
	return nil
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("cppcheck", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(fs.Output(), usage) }
	family := fs.String("family", "all", "")
	drivers := map[string]*string{
		"gcc":     fs.String("gcc", "gcc", ""),
		"g++":     fs.String("gxx", "g++", ""),
		"clang":   fs.String("clang", "clang", ""),
		"clang++": fs.String("clangxx", "clang++", ""),
	}
	gust := fs.String("gust", "", "")
	part := fs.String("part", "all", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q (see --help)", fs.Arg(0))
	}
	if *family != "all" && *family != "gcc" && *family != "clang" {
		return errors.New("expected --family all, gcc or clang (see --help)")
	}
	if *part != "all" && *part != "projects" && *part != "nested" {
		return errors.New("expected --part all, projects or nested (see --help)")
	}
	if *gust != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		return checkWorkers(ctx, *gust, *part, out)
	}
	root, err := os.MkdirTemp("", "gust-cppcheck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	fmt.Fprintln(out, "DRIVER   CASE               DIRECT A   DIRECT B   ISOLATED A+B   PP BYTES")
	for i, p := range probes {
		isClang := strings.HasPrefix(p.driver, "clang")
		if *family != "all" && isClang != (*family == "clang") {
			continue
		}
		driver, err := exec.LookPath(*drivers[p.driver])
		if err != nil {
			return fmt.Errorf("%s: %w", p.driver, err)
		}
		driver, err = filepath.Abs(driver)
		if err != nil {
			return err
		}
		a, err := observe(filepath.Join(root, fmt.Sprintf("%d-a", i)), driver, p, p.a, p.warning)
		if err != nil {
			return fmt.Errorf("%s %s A: %w", p.driver, p.name, err)
		}
		b, err := observe(filepath.Join(root, fmt.Sprintf("%d-b", i)), driver, p, p.b, "")
		if err != nil {
			return fmt.Errorf("%s %s B: %w", p.driver, p.name, err)
		}
		if err := compare(a, b); err != nil {
			return fmt.Errorf("%s %s: %w", p.driver, p.name, err)
		}
		fmt.Fprintf(out, "%-7s  %-17s  %-9s  %-9s  %-13s  %8d\n", p.driver, p.name, a.native, b.native, a.worker, len(a.preprocessed))
	}
	fmt.Fprintln(out, "PASS  Each pair had identical preprocessed bytes and isolated objects.\n      Direct builds differed in exit status or stored column number.")
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "cppcheck:", err)
		os.Exit(1)
	}
}
