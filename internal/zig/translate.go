package zig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gust/internal/store"
)

// Translation is a client-only Maker operation. Do not add it to IsCompile,
// which would also admit direct invocations and remote requests.
func (a Action) Translation() bool {
	return len(a.Args) != 0 && a.Args[0] == "translate-c"
}

// Computed include names can change which directory wins without changing
// any file in Zig's successful read list. Only use literal project probes.
var translationDirective = regexp.MustCompile(`#\s*(include(?:_next)?|import|embed)\b\s*([^\n]*)`)
var translationMacro = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*(?:=[+-]?[0-9]+)?$`)

func literalTranslationInputs(text []byte) bool {
	if bytes.Contains(text, []byte("##")) || bytes.Contains(text, []byte("%:")) || bytes.Contains(text, []byte("??")) ||
		bytes.Count(text, []byte("__has_include")) != len(hasLiteral.FindAll(text, -1)) {
		return false
	}
	for _, m := range translationDirective.FindAllSubmatch(text, -1) {
		if string(m[1]) == "embed" || len(m[2]) == 0 || (m[2][0] != '"' && m[2][0] != '<') {
			return false
		}
	}
	return true
}

func (p Plan) planTranslation(t Tool, shared *Sources, args []string) (Plan, error) {
	if runtime.GOOS != "linux" || t.Version != "0.17.1" || len(args) < 2 {
		return p, errors.New("translation cache requires Zig 0.17.1 on Linux")
	}
	for _, arg := range args {
		if !utf8.ValidString(arg) || strings.ContainsAny(arg, "\x00\r\n") || strings.HasPrefix(arg, "@") || strings.Contains(arg, "##") {
			return p, errors.New("invalid translation argument")
		}
	}
	// Maker always ends the options with one source. Keep its spelling
	// (including absolute vs relative paths) for __FILE__ and diagnostics.
	source := args[len(args)-1]
	ext := filepath.Ext(source)
	p.Name = strings.TrimSuffix(filepath.Base(source), ext)
	if (ext != ".h" && ext != ".c") || strings.HasPrefix(source, "-") || !safePath(p.Name) || filepath.Clean(source) != source {
		return p, errors.New("unsupported translation source")
	}
	src := newSources(p.Dir, shared)
	path, err := src.local(source)
	if err != nil {
		return p, err
	}
	if err := src.add(path, false, "", nil); err != nil {
		return p, err
	}
	p.Files = []store.File{src.files[path]}
	p.Foreign = &Foreign{native: true, Inputs: []string{abs(p.Dir, source)}}
	p.Args = []string{args[0]}
	for rest := args[1 : len(args)-1]; len(rest) > 0; {
		arg := rest[0]
		n := 1
		switch {
		case arg == "--cache-dir" || arg == "--global-cache-dir" || arg == "-target":
			if len(rest) < 2 || rest[1] == "" {
				return p, fmt.Errorf("missing value for %s", arg)
			}
			n = 2
			switch arg {
			case "--cache-dir":
				p.Cache = rest[1]
			case "--global-cache-dir":
				if abs(p.Dir, rest[1]) != t.Global {
					return p, errors.New("custom translation global cache")
				}
			case "-target":
				p.Foreign.native = strings.Contains(rest[1], "native")
				p.Args = append(p.Args, rest[:2]...)
			}
		case arg == "-lc" || arg == "-Osafe" || arg == "-Osmall" || arg == "-Ofast" || arg == "-Odebug":
			p.Args = append(p.Args, arg)
		case strings.HasPrefix(arg, "-I"), arg == "-isystem", arg == "-iquote", arg == "-idirafter",
			strings.HasPrefix(arg, "-D"), strings.HasPrefix(arg, "-U"), strings.HasPrefix(arg, "-std="):
			n, err = p.cFlag(rest)
			if err != nil {
				return p, err
			}
			// A command-line macro can introduce a probe absent from every
			// source file. Limit definitions to names and decimal integers.
			if strings.HasPrefix(arg, "-D") || strings.HasPrefix(arg, "-U") {
				macro := arg[2:]
				if n == 2 {
					macro = rest[1]
				}
				if !translationMacro.MatchString(macro) {
					return p, errors.New("unsupported translation macro")
				}
			}
			p.Args = append(p.Args, rest[:n]...)
		default:
			return p, fmt.Errorf("unsupported translation option %q", arg)
		}
		rest = rest[n:]
	}
	p.Args = append(p.Args, source)
	p.Cache = abs(p.Dir, p.Cache)
	err = p.finishForeign(t, shared)
	return p, err
}

// ParseResult checks both freshly collected files and restored manifests.
func (p Plan) ParseResult(result store.Result) (Report, error) {
	if p.Translation() && (len(result.Files) != 1 || result.Files[0].Path != p.Name+".zig" || result.Files[0].Exec) {
		return Report{}, errors.New("unexpected translation output")
	}
	return parse(result.Reply, p.Version, p.Translation())
}

// Zig can reuse stale translation manifests after adding a shadowing
// header. Use a fresh compiler cache on misses and stage only its output.
func (p Plan) compileTranslation(ctx context.Context, t Tool, s *store.Store) (store.Result, []Fact, error, error) {
	cache, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "translate-")
	if err != nil {
		return store.Result{}, nil, nil, err
	}
	defer os.RemoveAll(cache)
	before := p.Before(s)
	start := time.Now()
	// Zig builds its translator as a separate tool. That nested build reads
	// the cache environment even when the outer command has --global-cache-dir.
	env := []string{"ZIG_GLOBAL_CACHE_DIR=" + t.Global}
	if cc := os.Getenv("CC"); cc != "" {
		env = append(env, "CC="+cc)
	}
	result, report, log, err := p.run(ctx, t, p.Dir, cache, nil, env)
	if err != nil {
		return store.Result{}, nil, nil, err
	}
	if report.Hit || len(log) != 0 || !slices.ContainsFunc(report.Inputs, func(in string) bool {
		return (in[0] == 1 || in[0] == 5) && abs(p.Dir, in[1:]) == p.Foreign.Inputs[0]
	}) {
		return store.Result{}, nil, nil, errors.New("unverified translation reply")
	}
	// The root is in the action manifest for post-compile revalidation.
	// Include it in the header scan too, including negative __has_include.
	p.Files = nil
	facts, doubt := p.Observe(t, report, nil, start, before)
	result.Files, err = s.Capture(filepath.Join(cache, "o", report.Digest))
	return result, facts, doubt, err
}
