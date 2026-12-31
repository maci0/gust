package zig

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gust/internal/store"
)

// A foreign compilation uses C code, the C library or other native libraries.
// Zig finds most of those files itself, so Gust cannot list them beforehand.
// It asks afterwards, and keeps notes about what the result depended on.

const (
	maxNotes = 8       // different results remembered for one request
	maxFacts = 200_000 // paths that one result may depend on
	// Kernels record changes with a coarse clock.
	clockStep = 100 * time.Millisecond
)

// Fact is the state of one path. An empty hash means that no file was there.
type Fact struct {
	Path  string
	Hash  string      `json:",omitzero"`
	Stamp store.Stamp `json:",omitzero"` // zero if it proves nothing
}

// Notes describe one result: every file it read, and every place where
// another file would have changed it.
type Notes struct {
	Result string
	Facts  []Fact
}

// Foreign holds what a foreign compilation adds to its action.
type Foreign struct {
	Host   string   // the native system and its C compiler
	Dir    string   // debug information contains it
	Inputs []string // files named in the arguments, except Zig sources
	Search []string // header directories
	Libs   []string // names of native libraries
	LibDir []string
	links  bool // the result comes from a linker
	native bool
	whole  bool // the key covers the C and C++ parts of the Zig library
}

// bundled are the libraries that Zig can build itself.
var bundled = map[string]bool{"c": true, "c++": true, "c++abi": true, "stdc++": true, "unwind": true, "gcc_s": true, "gcc_eh": true}

func isForeign(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-cflags", "-I", "-isystem", "-iquote", "-idirafter", "-L":
			return true
		}
		if strings.HasPrefix(arg, "-l") || strings.HasPrefix(arg, "-I") || strings.HasPrefix(arg, "-L") || foreignFile(arg) {
			return true
		}
	}
	return false
}

func foreignFile(arg string) bool {
	if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "@") {
		return false
	}
	switch filepath.Ext(arg) {
	case ".c", ".cc", ".cpp", ".cxx", ".C", ".s", ".S", ".o", ".a", ".so":
		return true
	}
	return false
}

// foreignArg accepts one argument that pure Zig code does not have. It
// returns how many arguments it used, or zero if it is an ordinary one.
func (p *Plan) foreignArg(args []string) (int, error) {
	f, arg := p.Foreign, args[0]
	if foreignFile(arg) {
		f.Inputs = append(f.Inputs, abs(p.Dir, arg))
		return 1, nil
	}
	for _, opt := range []string{"-isystem", "-iquote", "-idirafter", "-I", "-L"} {
		value, used := "", 1
		if arg == opt {
			if len(args) < 2 {
				return 0, fmt.Errorf("missing value for %s", arg)
			}
			value, used = args[1], 2
		} else if v, ok := strings.CutPrefix(arg, opt); ok && len(opt) == 2 {
			value = v
		} else {
			continue
		}
		if value == "" || strings.ContainsAny(value, "\r\n") || opt == "-L" && strings.Contains(value, " ") {
			return 0, fmt.Errorf("unsupported directory for %s", opt)
		}
		if opt == "-L" {
			f.LibDir = append(f.LibDir, abs(p.Dir, value))
		} else {
			f.Search = append(f.Search, abs(p.Dir, value))
		}
		return used, nil
	}
	if strings.HasPrefix(arg, "-D") || strings.HasPrefix(arg, "-U") {
		return p.cFlag(args) // a macro for all C files of the module
	}
	if arg == "-cflags" {
		end := slices.Index(args, "--")
		if end < 0 {
			return 0, errors.New("unterminated -cflags")
		}
		for flags := args[1:end]; len(flags) > 0; {
			n, err := p.cFlag(flags)
			if err != nil {
				return 0, err
			}
			flags = flags[n:]
		}
		return end + 1, nil
	}
	if name, ok := strings.CutPrefix(arg, "-l"); ok && name != "" && !strings.ContainsAny(name, "/: ") {
		f.Libs = append(f.Libs, name)
		return 1, nil
	}
	return 0, nil
}

// cFlag admits C options by name, so that nothing can load another file or
// write one without being noticed.
func (p *Plan) cFlag(flags []string) (int, error) {
	flag := flags[0]
	switch flag {
	case "-D", "-U":
		if len(flags) < 2 {
			return 0, fmt.Errorf("missing value for %s", flag)
		}
		return 2, clockless([]byte(flags[1]))
	case "-w", "-ansi", "-pedantic", "-pedantic-errors", "-pthread", "-nostdinc", "-nostdinc++", "-g", "-v":
		return 1, nil
	}
	if strings.HasPrefix(flag, "-I") || strings.HasPrefix(flag, "-isystem") || strings.HasPrefix(flag, "-iquote") || strings.HasPrefix(flag, "-idirafter") {
		n, err := p.foreignArg(flags)
		if n == 0 && err == nil {
			err = fmt.Errorf("unsupported C option %q", flag)
		}
		return n, err
	}
	if strings.HasPrefix(flag, "-D") || strings.HasPrefix(flag, "-U") {
		return 1, clockless([]byte(flag))
	}
	ok := false
	switch {
	case strings.HasPrefix(flag, "-Wl,"), strings.HasPrefix(flag, "-Wp,"), strings.HasPrefix(flag, "-Wa,"):
	case strings.HasPrefix(flag, "-std="), strings.HasPrefix(flag, "-W"), strings.HasPrefix(flag, "-O"),
		strings.HasPrefix(flag, "-g"), strings.HasPrefix(flag, "-m"):
		ok = true
	case strings.HasPrefix(flag, "-f"):
		ok = true
		for _, no := range []string{"-fplugin", "-fpass-plugin", "-fmodule", "-fimplicit-module", "-fprebuilt", "-fprofile", "-fcs-profile",
			"-fcoverage", "-ftest-coverage", "-fsave", "-ftime-trace", "-fembed", "-fsanitize-", "-fxray", "-fms-", "-fauto-profile",
			"-fmemory-profile", "-frandomize", "-fbasic-block", "-fthinlto", "-fcrash", "-fproc-stat", "-fdiagnostics-", "-fbuild-session"} {
			ok = ok && !strings.HasPrefix(flag, no)
		}
	}
	// A path in any other option could name a file that nobody reports.
	if _, value, _ := strings.Cut(flag, "="); !ok || strings.ContainsAny(value, "/\\") {
		return 0, fmt.Errorf("unsupported C option %q", flag)
	}
	return 1, nil
}

// host identifies the native system for a foreign compilation. Zig asks the
// C compiler where the C library is, so a different one can change the result.
func (t Tool) host() (string, error) {
	cc := os.Getenv("CC")
	words := strings.Fields(cc)
	if len(words) == 0 {
		words = []string{"cc"}
	}
	host := fmt.Sprintf("%s\x00%s\x00%s", t.Target, t.CPU, cc)
	for _, word := range words {
		if strings.HasPrefix(word, "-") {
			continue
		}
		path, err := exec.LookPath(word)
		if err != nil {
			host += "\x00" + word + " is missing"
			continue
		}
		// The content, because the metadata differs on every new CI machine.
		program, err := look(path, nil)
		if err != nil {
			return "", err
		}
		host += "\x00" + path + "\x00" + program.Hash
	}
	return host, nil
}

// finishForeign completes the directories that Zig searches by itself. See
// std/zig/system/NativePaths.zig.
func (p *Plan) finishForeign(t Tool, shared *Sources) error {
	f := p.Foreign
	f.Dir = p.Dir
	f.links = p.Args[0] == "build-exe" || p.Args[0] == "test" || p.Args[0] == "build-lib" && slices.Contains(p.Args, "-dynamic")
	var err error
	// Zig builds its own C library, C++ library or sanitizer from sources that
	// it does not report. Otherwise the smaller identity is enough.
	f.whole = !f.native || slices.ContainsFunc(f.Libs, func(name string) bool { return name != "c" && bundled[name] }) ||
		slices.Contains(p.Args, "-fsanitize-thread") || slices.ContainsFunc(f.Inputs, func(path string) bool {
		return slices.Contains([]string{".cc", ".cpp", ".cxx", ".C"}, filepath.Ext(path))
	})
	if f.whole {
		if p.ToolID, err = shared.library(t); err != nil {
			return err
		}
	}
	if !f.native {
		// An option such as -march=native still depends on this processor.
		f.Host = t.CPU
		return nil
	}
	if f.Host, err = t.host(); err != nil {
		return err
	}
	arch, _, _ := strings.Cut(t.Target, "-")
	f.Search = append(f.Search, "/usr/local/include", "/usr/include")
	for _, dir := range []string{"/usr/local/lib64", "/usr/local/lib", "/lib64", "/lib", "/usr/lib64", "/usr/lib"} {
		f.LibDir = append(f.LibDir, dir)
	}
	for _, abi := range []string{"gnu", "musl"} {
		triple := arch + "-linux-" + abi
		f.Search = append(f.Search, "/usr/include/"+triple)
		f.LibDir = append(f.LibDir, "/usr/lib/"+triple, "/lib/"+triple)
	}
	return nil
}

// Key identifies the request. For a foreign compilation it leads to the notes
// of earlier results, not to a result.
func (p Plan) Key() string {
	if p.Foreign == nil {
		return p.Action.Key()
	}
	data, _ := json.Marshal(struct {
		Action
		Host, Dir string
	}{p.Action, p.Foreign.Host, p.Foreign.Dir})
	return store.Sum(append([]byte("gust-zig-foreign-v1\x00"), data...))
}

// Local reports whether the action has to run on this machine.
func (p Plan) Local() bool { return p.Script || p.Foreign != nil }

const (
	notesFile = "notes.json"
	notFile   = "not a file"
)

func (p Plan) notes(s *store.Store) []Notes {
	record, ok := s.Lookup(p.Key())
	if !ok || len(record.Files) != 1 || record.Files[0].Path != notesFile {
		return nil
	}
	data, err := os.ReadFile(s.Blob(record.Files[0].Hash))
	if err != nil || store.Sum(data) != record.Files[0].Hash {
		return nil
	}
	var all []Notes
	if json.Unmarshal(data, &all) != nil {
		return nil
	}
	return all
}

func (p Plan) saveNotes(s *store.Store, all []Notes) error {
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	f := store.File{Path: notesFile, Hash: store.Sum(data), Size: int64(len(data))}
	if err := s.Put(f, bytes.NewReader(data)); err != nil {
		return err
	}
	return s.Save(p.Key(), store.Result{Files: []store.File{f}})
}

// Recall returns the key of an earlier result whose notes are all still true.
func (p Plan) Recall(s *store.Store) (string, bool) {
	all := p.notes(s)
	for i, n := range all {
		if n.Result != resultKey(p.Key(), n.Facts) {
			continue
		}
		stale := false // some metadata changed, but not the content
		if !slices.ContainsFunc(n.Facts, func(f Fact) bool {
			now, err := look(f.Path, &f)
			stale = stale || now.Stamp != f.Stamp
			return err != nil || now.Hash != f.Hash
		}) {
			if stale || i > 0 {
				for j := range n.Facts {
					if now, err := look(n.Facts[j].Path, &n.Facts[j]); err == nil && now.Hash == n.Facts[j].Hash {
						n.Facts[j].Stamp = now.Stamp
					}
				}
				// Losing this only costs time.
				_ = p.saveNotes(s, slices.Concat([]Notes{n}, all[:i], all[i+1:]))
			}
			return n.Result, true
		}
	}
	return "", false
}

// Remember stores a finished result under the notes that Observe took.
func (p Plan) Remember(s *store.Store, facts []Fact, result store.Result) error {
	n := Notes{Result: resultKey(p.Key(), facts), Facts: facts}
	if err := s.Save(n.Result, result); err != nil {
		return err
	}
	all := slices.DeleteFunc(p.notes(s), func(old Notes) bool { return old.Result == n.Result })
	all = append([]Notes{n}, all...)
	return p.saveNotes(s, all[:min(len(all), maxNotes)])
}

func resultKey(request string, facts []Fact) string {
	var b bytes.Buffer
	b.WriteString("result\x00" + request)
	for _, f := range facts {
		fmt.Fprintf(&b, "\x00%s\x00%s", f.Path, f.Hash)
	}
	return store.Sum(b.Bytes())
}

// contents remembers hashes for this build. Many paths lead to the same
// library, because /lib is often a link to /usr/lib.
var contents sync.Map // store.Stamp -> string

// look returns the state of a path. It reads the content only if the metadata
// differs from what is known.
func look(path string, known *Fact) (Fact, error) {
	now := Fact{Path: path}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) || err != nil && strings.HasSuffix(err.Error(), "not a directory") {
		return now, nil
	}
	if err != nil {
		return now, err
	}
	if !info.Mode().IsRegular() {
		now.Hash = notFile
		return now, nil
	}
	stamp := store.StampOf(info)
	if known != nil && known.Hash != "" && known.Stamp == stamp {
		return *known, nil
	}
	if hash, ok := contents.Load(stamp); ok {
		now.Hash, now.Stamp = hash.(string), stamp
		return now, nil
	}
	asked := time.Now()
	file, err := store.Describe(path, notesFile)
	if err != nil {
		return now, err
	}
	again, err := os.Stat(path)
	if err != nil || store.StampOf(again) != stamp {
		return now, fmt.Errorf("%s changed while Gust read it", path)
	}
	now.Hash = file.Hash
	if stamp.SettledAt(asked) {
		now.Stamp = stamp
		contents.Store(stamp, now.Hash)
	}
	return now, nil
}

// unchangedSince reports whether the content cannot have changed after start.
func unchangedSince(stamp store.Stamp, start time.Time) bool {
	margin := clockStep
	if stamp.Change%int64(time.Second) == 0 {
		margin = store.Settled // This file system records whole seconds.
	}
	return time.Unix(0, stamp.Change).Add(margin).Before(start)
}

// observer collects facts about a compilation that has just finished.
type observer struct {
	p       Plan
	t       Tool
	start   time.Time
	before  map[string]string // content of files before the compilation
	facts   map[string]Fact
	scanned map[string]bool
	names   map[string]map[string]bool // header name -> directories of files that use it
	search  []string
	libDirs []string
	libs    map[string]bool
}

// Before returns the content of the files that earlier results depended on.
// It lets a file that was edited just before the build count as known.
func (p Plan) Before(s *store.Store) map[string]string {
	known := map[string]string{}
	if all := p.notes(s); len(all) > 0 {
		for _, f := range all[0].Facts {
			if now, err := look(f.Path, &f); err == nil {
				known[f.Path] = now.Hash
			}
		}
	}
	for _, path := range p.Foreign.Inputs {
		if now, err := look(path, nil); err == nil {
			known[path] = now.Hash
		}
	}
	return known
}

// Observe lists everything the result depended on, or explains why that is
// not possible. The log is what Zig printed with its verbose options.
func (p Plan) Observe(t Tool, r Report, log []byte, start time.Time, before map[string]string) ([]Fact, error) {
	if r.Hit && p.Foreign.links {
		return nil, errors.New("Zig took this result from its own cache")
	}
	o := observer{p: p, t: t, start: start, before: before, facts: map[string]Fact{}, scanned: map[string]bool{},
		names: map[string]map[string]bool{}, libs: map[string]bool{}, search: p.Foreign.Search, libDirs: p.Foreign.LibDir}
	known := map[string]bool{}
	for _, f := range p.Files {
		known[abs(p.Dir, f.Path)] = true
	}
	var read, own []string // own files come with Zig
	for _, input := range r.Inputs {
		path := input[1:]
		switch input[0] {
		case 2:
			if !p.Foreign.whole && !inToolchain(path) {
				return nil, fmt.Errorf("unverified Zig library input %q", path)
			}
			if !strings.HasSuffix(path, ".zig") {
				own = append(own, filepath.Join(t.Lib, path))
			}
			continue
		case 3:
			path = abs(p.Cache, path)
		case 4:
			if strings.HasPrefix(path, "b/") && strings.HasSuffix(path, "/builtin.zig") {
				continue
			}
			path = abs(t.Global, path)
		default:
			path = abs(p.Dir, path)
		}
		if o.library(path) {
			own = append(own, path)
		} else if !known[path] {
			read = append(read, path)
		}
	}
	if len(r.Inputs) == 0 {
		return nil, errors.New("missing file input report")
	}
	for _, path := range append(read, p.Foreign.Inputs...) {
		if err := o.file(path); err != nil {
			return nil, err
		}
	}
	if err := o.linker(log); err != nil {
		return nil, err
	}
	for _, path := range read {
		if err := o.headers(path); err != nil {
			return nil, err
		}
		// A name that reached #include through a macro is somewhere below a
		// search directory. Look for it in the others too.
		for _, dir := range o.search {
			if name, ok := strings.CutPrefix(path, dir+"/"); ok {
				o.name(name, dir)
			}
		}
	}
	// A project directory can shadow a header that Zig's own headers include.
	for _, path := range own {
		if err := o.headers(path); err != nil {
			return nil, err
		}
	}
	for name, dirs := range o.names {
		if filepath.IsAbs(name) {
			dirs = map[string]bool{"/": true}
		} else {
			for _, dir := range o.search {
				dirs[dir] = true
			}
		}
		for dir := range dirs {
			if err := o.probe(filepath.Join(dir, name)); err != nil {
				return nil, err
			}
		}
	}
	facts := make([]Fact, 0, len(o.facts))
	for _, f := range o.facts {
		facts = append(facts, f)
	}
	slices.SortFunc(facts, func(a, b Fact) int { return strings.Compare(a.Path, b.Path) })
	return facts, nil
}

// library reports whether the request already covers a file of Zig itself.
func (o *observer) library(path string) bool {
	return strings.HasPrefix(path, o.t.Lib+"/")
}

// file notes a file that the result used.
func (o *observer) file(path string) error {
	if err := o.probe(path); err != nil {
		return err
	}
	if o.facts[path].Hash == "" {
		return fmt.Errorf("%s disappeared", path)
	}
	return nil
}

// probe notes the state of a path, whether or not something is there.
func (o *observer) probe(path string) error {
	if _, ok := o.facts[path]; ok || o.library(path) {
		return nil
	}
	if len(o.facts) >= maxFacts {
		return errors.New("too many dependencies")
	}
	f, err := look(path, nil)
	if err != nil {
		return err
	}
	o.facts[path] = f
	if f.Hash == "" || f.Hash == notFile || o.before[path] == f.Hash || strings.HasPrefix(path, o.p.Cache+"/") {
		return nil // Zig names generated files after their content.
	}
	info, err := os.Stat(path)
	if err != nil || !unchangedSince(store.StampOf(info), o.start) {
		return fmt.Errorf("%s changed around the time of the build", filepath.Base(path))
	}
	return nil
}

func (o *observer) name(name, dir string) {
	if o.names[name] == nil {
		o.names[name] = map[string]bool{}
	}
	o.names[name][dir] = true
}

var (
	quoted     = regexp.MustCompile(`"([^"\n]+)"|<([^<>\n]+)>`)
	hasLiteral = regexp.MustCompile(`has_(?:include|include_next|embed)\s*\(\s*["<]`)
	hasAny     = regexp.MustCompile(`has_(?:include|include_next|embed)\s*\(`)
	assembly   = regexp.MustCompile(`incbin|\.include\b`)
	clocks     = regexp.MustCompile(`__(?:DATE|TIME|TIMESTAMP)__`)
	joined     = regexp.MustCompile(`\\[ \t]*\r?\n`)
)

func clockless(text []byte) error {
	if clocks.Match(text) {
		return errors.New("the result contains the time of the build")
	}
	return nil
}

// headers collects every header name a file could ask for.
func (o *observer) headers(path string) error {
	if o.scanned[path] {
		return nil
	}
	o.scanned[path] = true
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() > 64<<20 {
		return fmt.Errorf("%s is too large to scan", path)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if object(text) {
		return nil
	}
	text = joined.ReplaceAll(text, nil)
	system := strings.HasPrefix(path, "/usr/include/") || strings.HasPrefix(path, "/usr/lib") || o.library(path)
	if !system {
		if err := clockless(text); err != nil {
			return err
		}
		if assembly.Match(text) {
			return fmt.Errorf("%s includes files through the assembler", filepath.Base(path))
		}
		if len(hasAny.FindAll(text, -1)) != len(hasLiteral.FindAll(text, -1)) {
			return fmt.Errorf("%s uses a macro in __has_include", filepath.Base(path))
		}
	}
	for line := range bytes.Lines(text) {
		if !bytes.ContainsAny(line, "#%") {
			continue
		}
		for _, m := range quoted.FindAllSubmatch(line, -1) {
			name := string(m[1]) + string(m[2])
			if !utf8.ValidString(name) {
				return fmt.Errorf("%s names a file in an unknown encoding", filepath.Base(path))
			}
			if len(name) < 256 && !strings.Contains(name, "\x00") {
				o.name(name, filepath.Dir(path))
			}
		}
	}
	return nil
}

// linker notes the libraries in Zig's own description of its linker calls.
func (o *observer) linker(log []byte) error {
	var files []string
	for line := range strings.Lines(string(log)) {
		words := strings.Fields(line)
		for i, word := range words {
			switch {
			case word == "-L" && i+1 < len(words):
				o.libDirs = append(o.libDirs, abs(o.p.Dir, words[i+1]))
			case strings.HasPrefix(word, "-L") && len(word) > 2:
				o.libDirs = append(o.libDirs, abs(o.p.Dir, word[2:]))
			case strings.HasPrefix(word, "-l:/"):
				files = append(files, word[3:])
			case strings.HasPrefix(word, "-l"):
				o.libs[word[2:]] = true
			case (word == "-isystem" || word == "-I" || word == "-iquote" || word == "-idirafter") && i+1 < len(words):
				o.search = append(o.search, abs(o.p.Dir, words[i+1]))
			case strings.HasPrefix(word, "/") && i > 0:
				files = append(files, word)
			}
		}
	}
	for _, name := range o.p.Foreign.Libs {
		o.libs[name] = true
	}
	for len(files) > 0 {
		path := filepath.Clean(files[0])
		files = files[1:]
		if _, seen := o.facts[path]; seen || o.library(path) || strings.HasPrefix(path, o.t.Global+"/") || strings.HasPrefix(path, o.p.Cache+"/") {
			continue
		}
		if err := o.probe(path); err != nil {
			return err
		}
		more, err := o.script(path)
		if err != nil {
			return err
		}
		files = append(files, more...)
		if name, ok := strings.CutPrefix(filepath.Base(path), "lib"); ok {
			name, _, _ = strings.Cut(name, ".")
			o.libs[name] = true
		}
	}
	slices.Sort(o.libDirs)
	o.libDirs = slices.Compact(o.libDirs)
	for done := map[string]bool{}; len(done) < len(o.libs); {
		for name := range o.libs {
			if done[name] {
				continue
			}
			done[name] = true
			for _, dir := range o.libDirs {
				for _, ext := range []string{".so", ".a"} {
					path := filepath.Join(dir, "lib"+name+ext)
					if err := o.probe(path); err != nil {
						return err
					}
					more, err := o.script(path)
					if err != nil {
						return err
					}
					for _, path := range more {
						if err := o.probe(path); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}

// object recognizes machine code and archives, which name no other files.
func object(data []byte) bool {
	for _, magic := range []string{"\x7fELF", "!<arch>\n", "\x00asm", "\xcf\xfa\xed\xfe", "BC\xc0\xde"} {
		if bytes.HasPrefix(data, []byte(magic)) {
			return true
		}
	}
	return false
}

// script returns the files that a linker script names. Most libraries are
// binary files and name none.
func (o *observer) script(path string) ([]string, error) {
	if h := o.facts[path].Hash; h == "" || h == notFile || filepath.Ext(path) != ".so" && filepath.Ext(path) != ".a" {
		return nil, nil
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	text, err := io.ReadAll(io.LimitReader(in, 64<<10))
	if err != nil {
		return nil, err
	}
	switch {
	case object(text):
		return nil, nil
	case bytes.HasPrefix(text, []byte("!<thin>\n")):
		return nil, fmt.Errorf("%s is a thin archive", path)
	}
	var files []string
	for _, word := range strings.FieldsFunc(string(text), func(r rune) bool { return strings.ContainsRune(" \t\r\n(),;", r) }) {
		if strings.HasPrefix(word, "-l") {
			o.libs[word[2:]] = true
		} else if strings.HasPrefix(word, "/") && word != "/" && !strings.HasPrefix(word, "/*") {
			files = append(files, filepath.Clean(word))
		} else if strings.Contains(word, ".so") || strings.HasSuffix(word, ".a") {
			for _, dir := range append(o.libDirs, filepath.Dir(path)) {
				files = append(files, filepath.Join(dir, word))
			}
		}
	}
	return files, nil
}
