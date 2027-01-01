// Package c3compile admits one complete invocation of the static C3 compiler.
package c3compile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"gust/internal/repro"
	"gust/internal/store"
)

const Version = "c3c-0.8.7-v1"

// Compiler is the static Linux x86-64 distribution, including LLVM and LLD.
func Compiler() store.File {
	return store.File{Path: "c3c", Size: 121366912, Exec: true, Hash: "7b99bf66a509e437750d225b5ff1fef3dabae0c212ceb1ee2f90abfe6cf449d3"}
}

var (
	name        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	source      = regexp.MustCompile(`^([a-zA-Z0-9_]+/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*\.c3[it]?$`)
	unsupported = errors.New("unsupported C3 command, inputs or options")
	changed     = errors.New("C3 inputs changed")
)

type Action struct {
	Args  []string
	Epoch string
	Files []store.File
}

type Plan struct {
	Action
	Output, Message      string
	Executable, Portable bool
	Key                  string
	sources              []string
	stamps               []store.Stamp
	previous             store.Stamp
}

func parse(args []string) (Plan, error) {
	p := Plan{Action: Action{Args: args}}
	if len(args) < 1 || !slices.Contains([]string{"compile", "compile-only", "build"}, args[0]) {
		return p, unsupported
	}
	project := args[0] == "build"
	p.Executable = args[0] != "compile-only"
	var emit, out string
	var quiet, single, nostd, nolibc, noDebug, cpu, libc, one bool
	for i := 1; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-q", "--quiet":
			quiet = true
		case "--use-stdlib=no":
			nostd = true
		case "--link-libc=no":
			nolibc = true
		case "--single-module=yes":
			single = true
		case "-g0":
			noDebug = true
		case "--linux-libc=gnu":
			libc = true
		case "--x86cpu=baseline":
			cpu = true
		case "-O0", "-O1", "-O2", "-O3", "-O4", "-O5", "-Os", "-Oz", "--linker=builtin", "--no-entry", "--ansi=yes", "--ansi=no":
		case "-o", "--emit-only", "--threads", "--target", "--lib":
			i++
			if i == len(args) {
				return p, unsupported
			}
			v := args[i]
			switch {
			case arg == "-o" && out == "" && !project && name.MatchString(strings.TrimSuffix(v, ".o")):
				out = v
			case arg == "--emit-only" && emit == "" && !p.Executable && name.MatchString(v):
				emit = v
			case arg == "--threads" && v == "1":
				one = true
			case arg == "--target" && v == "linux-x64":
			case arg == "--lib" && name.MatchString(v) && !project:
			default:
				return p, unsupported
			}
		default:
			if project || !source.MatchString(arg) {
				return p, unsupported
			}
			p.sources = append(p.sources, arg)
		}
	}
	if project {
		return p, nil
	}
	if !nostd || len(p.sources) == 0 {
		return p, unsupported
	}
	switch {
	case p.Executable && out != "" && nolibc:
		p.Output = out
		p.Message = fmt.Sprintf("Program linked to executable './%s'.\n", out)
	case !p.Executable && out != "" && strings.HasSuffix(out, ".o") && single && emit == "":
		p.Output = out
		p.Message = fmt.Sprintf("Object file './%s' created.\n", out)
	case !p.Executable && emit != "" && !single && out == "":
		p.Output = "obj/linux-x64/" + emit + ".o"
		p.Message = "Object files written to './obj/linux-x64'.\n"
	default:
		return p, unsupported
	}
	if quiet {
		p.Message = ""
	}
	p.Portable = !p.Executable && noDebug && cpu && libc && one && !slices.Contains(args, "--lib")
	return p, nil
}

func key(a Action, local string) string {
	data, _ := json.Marshal([]any{Version, Compiler(), a, local})
	return store.Sum(data)
}

// Validate reconstructs output names from the command, independently of the client.
func (a Action) Validate() (Plan, error) {
	p, err := parse(a.Args)
	if err != nil || !p.Portable || repro.ValidateSourceDateEpoch(a.Epoch) != nil || store.Validate(a.Files) != nil || len(p.sources) != len(a.Files) {
		return p, unsupported
	}
	for i, f := range a.Files {
		if f.Path != p.sources[i] || f.Exec || f.Size > maxSource {
			return p, unsupported
		}
	}
	p.Action = a
	p.Key = key(a, "")
	return p, nil
}

func (p Plan) Check(result store.Result) error {
	if len(result.Files) != 1 || store.Validate(result.Files) != nil || result.Files[0].Path != p.Output || result.Files[0].Exec != p.Executable || result.Files[0].Size < 64 || string(result.Reply) != p.Message {
		return errors.New("unexpected C3 result")
	}
	return nil
}

func stamp(path string) (store.Stamp, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return store.Stamp{}, unsupported
	}
	return store.StampOf(st), nil
}

// Cache only the positive digest match. A changed or unsettled file is rehashed.
func identify(cache, exe string) (store.Stamp, error) {
	st, err := stamp(exe)
	if err != nil || st.Size != Compiler().Size || st.Mode&0111 == 0 {
		return st, unsupported
	}
	id := store.Sum([]byte(fmt.Sprint(Compiler(), st)))
	note := filepath.Join(cache, "support", "c3", id)
	settled := st.SettledAt(time.Now())
	if data, _ := os.ReadFile(note); settled && string(data) == id {
		return st, nil
	}
	f, err := store.Describe(exe, "c3c")
	after, _ := stamp(exe)
	if err != nil || f != Compiler() || after != st {
		return st, unsupported
	}
	if settled {
		_ = store.Atomic(note, 0600, func(w io.Writer) error { _, err := io.WriteString(w, id); return err })
	}
	return st, nil
}

func (p *Plan) destination(dir string) error {
	parent := filepath.Dir(p.Output)
	if !p.Executable {
		parent = "obj/linux-x64"
	}
	for ; parent != "."; parent = filepath.Dir(parent) {
		if fi, err := os.Lstat(filepath.Join(dir, parent)); !os.IsNotExist(err) && (err != nil || !fi.IsDir()) {
			return unsupported
		}
	}
	fi, err := os.Lstat(filepath.Join(dir, p.Output))
	if os.IsNotExist(err) {
		p.previous = store.Stamp{}
		return nil
	}
	if err != nil || fi.Mode() != (store.File{Exec: p.Executable}).Mode() || fi.Sys().(*syscall.Stat_t).Nlink != 1 || syscall.Access(filepath.Join(dir, p.Output), 2) != nil {
		return unsupported
	}
	p.previous = store.StampOf(fi)
	return nil
}
