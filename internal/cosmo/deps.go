package cosmo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
)

// Discover finds every source and header file read by inv. For fat drivers it
// probes both the x86_64 and aarch64 legs in parallel so architecture-guarded
// includes (#ifdef __x86_64__ / #ifdef __aarch64__) are captured completely.
func Discover(ctx context.Context, exe string, inv Invocation, env []string) ([]string, error) {
	bin := filepath.Dir(exe)
	root := filepath.Dir(bin)
	tmp, err := os.MkdirTemp("", "gust-cosmo-deps-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	type leg struct {
		arch    string
		depFile string
	}
	var legs []leg
	if inv.Driver.Fat {
		legs = []leg{
			{arch: "x86_64", depFile: filepath.Join(tmp, "x86_64.d")},
			{arch: "aarch64", depFile: filepath.Join(tmp, "aarch64.d")},
		}
	} else {
		legs = []leg{
			{arch: inv.Driver.Arch, depFile: filepath.Join(tmp, inv.Driver.Arch+".d")},
		}
	}

	results := make([][]string, len(legs))
	errs := make([]error, len(legs))
	var wg sync.WaitGroup
	for i, l := range legs {
		wg.Go(func() {
			cc, args := probeCommand(bin, root, inv, l.arch, l.depFile)
			run := func(program string, args ...string) ([]byte, error) {
				cmd := exec.CommandContext(ctx, program, args...)
				cmd.Dir = inv.Dir
				cmd.Env = env
				return cmd.CombinedOutput()
			}
			out, err := run(cc, args...)
			if errors.Is(err, syscall.ENOEXEC) {
				// These programs are also shell scripts. Without the ape loader,
				// the kernel refuses them and only a shell can start them.
				out, err = run("/bin/sh", append([]string{cc}, args...)...)
			}
			if err != nil {
				errs[i] = fmt.Errorf("dependency scan (%s) failed: %w: %s", l.arch, err, strings.TrimSpace(string(out)))
				return
			}
			data, err := os.ReadFile(l.depFile)
			if err != nil {
				errs[i] = err
				return
			}
			deps, err := ParseDepfile(data, inv.Dir)
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = deps
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	all := make([]string, 0, len(results[0])+1)
	all = append(all, inv.Source)
	for _, deps := range results {
		all = append(all, deps...)
	}
	slices.Sort(all)
	return slices.Compact(all), nil
}

// probeCommand constructs the exact underlying compiler command for -M
// dependency scanning of one architecture leg, mirroring cosmocc / cosmocross.
func probeCommand(bin, root string, inv Invocation, arch, depFile string) (string, []string) {
	var cc string
	var args []string
	if inv.UseClang {
		cc = filepath.Join(root, "libexec", "clang")
		args = append(args, "--target="+arch)
	} else {
		name := arch + "-linux-cosmo-gcc"
		if inv.CXX {
			name = arch + "-linux-cosmo-g++"
		}
		cc = filepath.Join(bin, name)
	}

	// Platform macros match cosmocc / cosmocross.
	args = append(args, "-D__COSMOPOLITAN__", "-D__COSMOCC__")
	if inv.Driver.Fat {
		args = append(args, "-D__FATCOSMOCC__")
	}
	if inv.MCosmo {
		args = append(args, "-D_COSMO_SOURCE")
	}
	args = append(args, "-include", "libc/integral/normalize.inc")

	if inv.CXX {
		args = append(args, "-std=gnu++17")
		args = append(args, "-isystem", filepath.Join(root, "include", "third_party", "libcxx"))
	} else {
		args = append(args, "-std=gnu17")
	}
	if !inv.Driver.Fat && inv.Cosmos != "" {
		args = append(args, "-isystem", filepath.Join(inv.Cosmos, "include"))
	}
	args = append(args, "-nostdinc", "-isystem", filepath.Join(root, "include"))

	if arch == "x86_64" {
		if inv.Mode != "optlinux" && inv.Mode != "tinylinux" {
			args = append(args, "-mno-red-zone")
		}
		if inv.Mode == "tiny" || inv.Mode == "x86_64-tiny" {
			args = append(args, "-mlong-double-64")
		}
	} else if arch == "aarch64" {
		args = append(args, "-fsigned-char")
	}

	if inv.Driver.Fat && inv.Opt != "-Os" &&
		inv.Mode != "tiny" && inv.Mode != "optlinux" && inv.Mode != "tinylinux" {
		args = append(args, "-DFTRACE", "-DSYSDEBUG")
	}

	args = append(args, inv.PrepFlags...)
	if arch == "x86_64" {
		args = append(args, inv.X86PrepFlags...)
	} else if arch == "aarch64" {
		args = append(args, inv.ArmPrepFlags...)
	}

	args = append(args, "-M", "-MF", depFile, inv.SourceArg)
	return cc, args
}

// ParseDepfile parses a GCC/Clang Makefile dependency file and returns the
// normalized absolute prerequisite paths.
func ParseDepfile(data []byte, dir string) ([]string, error) {
	// Join backslash-newline continuations (both LF and CRLF).
	text := strings.ReplaceAll(string(data), "\\\r\n", " ")
	text = strings.ReplaceAll(text, "\\\n", " ")

	var deps []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		colon := findTargetColon(line)
		if colon < 0 {
			continue
		}
		rest := line[colon+1:]
		for _, tok := range splitMakeTokens(rest) {
			if tok == "" {
				continue
			}
			deps = append(deps, resolvePath(dir, tok))
		}
	}
	if len(deps) == 0 {
		return nil, errors.New("empty dependency list")
	}
	slices.Sort(deps)
	return slices.Compact(deps), nil
}

// findTargetColon locates the unescaped ':' separating Make target from prerequisites.
func findTargetColon(line string) int {
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) {
			i++
			continue
		}
		if line[i] == ':' {
			return i
		}
	}
	return -1
}

// splitMakeTokens splits Make prerequisites, unescaping "\ ", "\#", and "$$".
func splitMakeTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			flush()
		case c == '\\' && i+1 < len(s):
			next := s[i+1]
			if next == ' ' || next == '#' || next == '\\' || next == ':' {
				cur.WriteByte(next)
				i++
			} else {
				cur.WriteByte(c)
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '$':
			cur.WriteByte('$')
			i++
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return tokens
}

// traceable rejects a file whose result depends on more than the files that
// the scan lists. The clock is one case. The others name files that -M never
// mentions: those only tested for, and those read by the assembler.
func traceable(data []byte) error {
	for _, tok := range []string{"__DATE__", "__TIME__", "__TIMESTAMP__", "__has_include", "__has_embed", "incbin", ".include"} {
		if bytes.Contains(data, []byte(tok)) {
			return fmt.Errorf("input uses %s", tok)
		}
	}
	return nil
}
