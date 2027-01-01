package c3compile

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"gust/internal/repro"
	"gust/internal/store"
)

const maxSource = 16 << 20

var (
	clockOrIO   = regexp.MustCompile(`\$\$(TIME|DATE|FILEPATH|PROJECT_PATH)|\$(include|embed|exec)|\b(asm|link)\b`)
	lineComment = regexp.MustCompile(`(?m)^[ \t]*//[^\n]*`)
	lastComma   = regexp.MustCompile(`,\s*}`)
)

func (p *Plan) read(dir, path string) ([]byte, error) {
	full := filepath.Join(dir, path)
	before, err := stamp(full)
	if err != nil || before.Size > maxSource || before.Mode&0111 != 0 || len(p.Files) >= store.MaxFiles {
		return nil, unsupported
	}
	data, err := os.ReadFile(full)
	after, _ := stamp(full)
	if err != nil || before != after || int64(len(data)) != before.Size {
		return nil, changed
	}
	p.Files = append(p.Files, store.File{Path: path, Hash: store.Sum(data), Size: int64(len(data))})
	p.stamps = append(p.stamps, before)
	return data, nil
}

func (p *Plan) addSource(dir, path string) error {
	for base := filepath.Dir(path); base != "."; base = filepath.Dir(base) {
		if fi, err := os.Lstat(filepath.Join(dir, base)); err != nil || !fi.IsDir() {
			return unsupported
		}
	}
	data, err := p.read(dir, path)
	if err != nil || clockOrIO.Match(data) || bytes.Contains(data, []byte("PROJECT_PATH")) {
		return unsupported
	}
	return nil
}

// Both source globs and library lookup follow readdir order in C3.
func inCompilerOrder(path string) ([]os.DirEntry, error) {
	d, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.ReadDir(-1)
}

func (p *Plan) scan(dir, base string, recursive bool) error {
	entries, err := inCompilerOrder(filepath.Join(dir, base))
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		path := filepath.Join(base, ent.Name())
		if ent.Type()&os.ModeSymlink != 0 {
			return unsupported
		}
		switch filepath.Ext(path) {
		case ".c3", ".c3t", ".c3i":
			if err := p.addSource(dir, path); err != nil {
				return err
			}
		default:
			if recursive && ent.IsDir() {
				if err := p.scan(dir, path, true); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Accept only source-only packages with C3's implicit, non-recursive source search.
func (p *Plan) libraries(dir string) error {
	entries, err := inCompilerOrder(dir)
	if err != nil {
		return err
	}
	providers := make(map[string]bool)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".") || !strings.HasSuffix(ent.Name(), ".c3l") {
			continue
		}
		p.Portable = false
		if !ent.IsDir() {
			return unsupported
		}
		data, err := p.read(dir, filepath.Join(ent.Name(), "manifest.json"))
		var manifest struct {
			Provides string `json:"provides"`
			Version  string `json:"version"`
		}
		if err != nil || json.Unmarshal(data, &manifest, json.RejectUnknownMembers(true)) != nil || !name.MatchString(manifest.Provides) || providers[manifest.Provides] {
			return unsupported
		}
		providers[manifest.Provides] = true
		if err := p.scan(dir, ent.Name(), false); err != nil {
			return err
		}
	}
	return nil
}

func (p *Plan) project(dir string) error {
	if _, err := os.Lstat(filepath.Join(dir, "project.json5")); !os.IsNotExist(err) {
		return unsupported
	}
	data, err := p.read(dir, "project.json")
	if err != nil {
		return err
	}
	data = lineComment.ReplaceAll(data, nil)
	if bytes.ContainsAny(data, "$\\") {
		return unsupported
	}
	var fields map[string]any
	if json.Unmarshal(lastComma.ReplaceAll(data, []byte("}")), &fields) != nil {
		return unsupported
	}
	for k := range fields {
		switch k {
		case "langrev", "warnings", "authors", "version", "test-sources", "memory-env", "opt", "optlevel", "optsize", "reloc", "trap-on-wrap", "safe", "single-module", "soft-float", "strip-unused", "symtab", "dependencies",
			"targets", "target", "cpu", "output", "linker", "link-libc", "use-stdlib", "dependency-search-paths", "sources":
		default:
			return unsupported
		}
	}
	targets, _ := fields["targets"].(map[string]any)
	dirs, _ := fields["dependency-search-paths"].([]any)
	if len(targets) != 1 || len(dirs) != 0 || fields["target"] != "linux-x64" || fields["cpu"] != "generic" || fields["output"] != "." || fields["linker"] != "builtin" || fields["link-libc"] != false || fields["use-stdlib"] != false {
		return unsupported
	}
	for id, raw := range targets {
		cfg, _ := raw.(map[string]any)
		if !name.MatchString(id) || len(cfg) != 1 || cfg["type"] != "executable" {
			return unsupported
		}
		p.Output = id
	}
	if !slices.Contains(p.Args, "-q") && !slices.Contains(p.Args, "--quiet") {
		p.Message = fmt.Sprintf("Program linked to executable './%s'.\n", p.Output)
	}
	for _, sub := range []string{"build", "build/obj", "build/obj/linux-x64"} {
		if fi, err := os.Lstat(filepath.Join(dir, sub)); !os.IsNotExist(err) && (err != nil || !fi.IsDir()) {
			return unsupported
		}
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "build/obj/linux-x64")); len(entries) != 0 || (err != nil && !os.IsNotExist(err)) {
		return unsupported
	}
	paths, _ := fields["sources"].([]any)
	if len(paths) == 0 {
		return unsupported
	}
	for _, raw := range paths {
		path, _ := raw.(string)
		if path == "./**" || path == "src/**" {
			base := filepath.Dir(path)
			if fi, err := os.Lstat(filepath.Join(dir, base)); err != nil || !fi.IsDir() {
				return unsupported
			}
			if err := p.scan(dir, base, true); err != nil {
				return err
			}
		} else if !source.MatchString(path) || p.addSource(dir, path) != nil {
			return unsupported
		}
	}
	return nil
}

// Host defaults depend on the CPU and on which libc probes succeed.
func localKey(host fs.FS, dir, exe string, a Action) (string, error) {
	parts := []string{"c3-local-v2", dir, exe, os.Getenv("BUILD_PATH_PREFIX_MAP")}
	for _, path := range []string{"/proc/sys/kernel/random/boot_id", "/sys/devices/system/cpu/modalias"} {
		b, err := fs.ReadFile(host, strings.TrimPrefix(path, "/"))
		if err != nil {
			return "", err
		}
		parts = append(parts, string(b))
	}
	for _, path := range []string{"/lib/libc.so.6", "/usr/lib/libc.so.6", "/lib64/libc.so.6", "/lib/x86_64-linux-gnu/libc.so.6", "/usr/lib/x86_64-linux-gnu/libc.so.6", "/lib/aarch64-linux-gnu/libc.so.6", "/usr/lib/aarch64-linux-gnu/libc.so.6", "/lib/ld-musl-x86_64.so.1", "/lib/ld-musl-aarch64.so.1"} {
		if _, err := fs.Stat(host, strings.TrimPrefix(path, "/")); err == nil {
			parts = append(parts, path)
		}
	}
	return key(a, strings.Join(parts, "\x00")), nil
}

func Inspect(cache, dir, exe string, args []string) (Plan, error) {
	p, err := parse(args)
	epoch, _, epochErr := repro.LookupSourceDateEpoch()
	prefix := os.Getenv("BUILD_PATH_PREFIX_MAP")
	_, prefixErr := repro.ParsePrefixMap(prefix)
	if err != nil || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || epochErr != nil || prefixErr != nil || os.Getenv("C3C_LIB") != "" {
		return p, unsupported
	}
	p.Epoch = epoch
	st, err := identify(cache, exe)
	if err != nil {
		return p, errors.New("requires the static C3 0.8.7 Linux release")
	}
	p.stamps = append(p.stamps, st)
	if args[0] == "build" {
		if err := p.project(dir); err != nil {
			return p, err
		}
	}
	for _, path := range p.sources {
		if err := p.addSource(dir, path); err != nil {
			return p, err
		}
	}
	if p.libraries(dir) != nil || store.Validate(p.Files) != nil || p.destination(dir) != nil {
		return p, unsupported
	}
	if prefix != "" {
		p.Portable = false
	}
	if !p.Portable {
		p.Key, err = localKey(os.DirFS("/"), dir, exe, p.Action)
		return p, err
	}
	p.Key = key(p.Action, "")
	return p, nil
}

func (p Plan) Current(cache, dir, exe string) bool {
	next, err := Inspect(cache, dir, exe, p.Args)
	return err == nil && p.Key == next.Key && slices.Equal(p.stamps, next.stamps)
}
