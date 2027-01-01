// Command changecheck lists untested Go blocks touched since a Git merge base.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const usage = `USAGE
  scripts/headless.sh go run ./scripts/changecheck [options] PROFILE

OPTIONS
  --base REF       Compare against the merge base with REF (default origin/main)
  --require-full   Fail on missing profiles or untested changed blocks

EXAMPLES
  make coverage BASE=v0.10.0
  scripts/headless.sh go run ./scripts/changecheck --require-full .scratch/coverage.out
`

type span struct{ start, end int }

type location struct {
	start, startCol, end, endCol uint32
}
type count struct {
	weight int
	hit    bool
}

type file struct {
	changes     []span
	blocks      map[location]count
	measured    bool
	hits, total int
}

type change map[string]*file

var hunk = regexp.MustCompile(`^@@ -[0-9]+(,[0-9]+)? \+([0-9]+)(,([0-9]+))? @@`)

// Only consume +++ inside a new file header. An added raw Go string can
// itself contain a line that looks like a patch header.
func changed(data []byte) (change, error) {
	files := change{}
	var current *file
	header := false
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		switch {
		case bytes.HasPrefix(line, []byte("diff --git ")):
			header, current = true, nil
		case header && bytes.HasPrefix(line, []byte("+++ ")):
			name := strings.TrimSuffix(string(line[4:]), "\t")
			if strings.HasPrefix(name, "\"") {
				var err error
				name, err = strconv.Unquote(name)
				if err != nil {
					return nil, err
				}
			}
			path, ok := strings.CutPrefix(name, "b/")
			if !ok {
				return nil, fmt.Errorf("invalid diff path %q", name)
			}
			current = &file{}
			files[path] = current
			header = false
		case bytes.HasPrefix(line, []byte("@@ ")):
			m := hunk.FindSubmatch(line)
			if current == nil || m == nil {
				return nil, fmt.Errorf("invalid hunk %q", line)
			}
			first, err := strconv.Atoi(string(m[2]))
			n := 1
			if len(m[4]) != 0 && err == nil {
				n, err = strconv.Atoi(string(m[4]))
			}
			if err != nil {
				return nil, err
			}
			if n > 0 {
				current.changes = append(current.changes, span{first, first + n - 1})
			}
		case bytes.HasPrefix(line, []byte("Binary files ")):
			return nil, errors.New("cannot measure binary Go source")
		}
	}
	return files, nil
}

// Parse the scanner buffer in place. The result is valid only until Scan.
func record(line []byte) (path []byte, loc location, c count, ok bool) {
	p, rest, _ := bytes.Cut(line, []byte(":"))
	path, ok = bytes.CutPrefix(p, []byte("gust/"))
	if !ok || !bytes.HasSuffix(path, []byte(".go")) {
		return nil, loc, c, false
	}
	var fields [6]uint32
	for i, sep := range []byte(".,.  \x00") {
		at := len(rest)
		if sep != 0 {
			at = bytes.IndexByte(rest, sep)
			if at < 0 {
				return nil, loc, c, false
			}
		}
		v, err := strconv.ParseUint(string(rest[:at]), 10, 32)
		if err != nil || i < 4 && v == 0 {
			return nil, loc, c, false
		}
		fields[i] = uint32(v)
		if sep != 0 {
			rest = rest[at+1:]
		}
	}
	loc = location{fields[0], fields[1], fields[2], fields[3]}
	return path, loc, count{int(fields[4]), fields[5] != 0},
		loc.start < loc.end || loc.start == loc.end && loc.startCol <= loc.endCol
}

func (files change) read(r io.Reader) error {
	scan := bufio.NewScanner(r)
	if !scan.Scan() || !slices.Contains([]string{"mode: set", "mode: atomic", "mode: count"}, scan.Text()) {
		return errors.New("invalid Go coverage header")
	}
	for scan.Scan() {
		path, loc, c, ok := record(scan.Bytes())
		if !ok {
			return fmt.Errorf("invalid Gust coverage record %q", scan.Text())
		}
		f := files[string(path)]
		if f == nil {
			continue
		}
		f.measured = true
		// Git hunks are ordered. A block spanning two changed lines still
		// contributes its statement count just once.
		i := sort.Search(len(f.changes), func(i int) bool { return f.changes[i].end >= int(loc.start) })
		if c.weight == 0 || i == len(f.changes) || f.changes[i].start > int(loc.end) {
			continue
		}
		// -coverpkg can report the same block in several test binaries.
		// Count it once, exercised if any of the binaries ran it.
		if f.blocks == nil {
			f.blocks = make(map[location]count)
		}
		prev, exists := f.blocks[loc]
		if !exists {
			f.total += c.weight
		} else if prev.weight != c.weight {
			return fmt.Errorf("conflicting statement counts at %s:%d", path, loc.start)
		}
		if c.hit && !prev.hit {
			f.hits += c.weight
		}
		c.hit = c.hit || prev.hit
		f.blocks[loc] = c
	}
	return scan.Err()
}

func (files change) report(out io.Writer, strict bool) error {
	hits, total, missing := 0, 0, 0
	fmt.Fprintln(out, "CHANGED GO BLOCKS   STATEMENTS   FILE")
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f := files[name]
		if len(f.changes) == 0 {
			continue
		}
		if !f.measured {
			missing++
			fmt.Fprintf(out, "no profile                       %s\n", name)
			continue
		}
		if f.total == 0 {
			fmt.Fprintf(out, "no statements                    %s\n", name)
			continue
		}
		hits += f.hits
		total += f.total
		fmt.Fprintf(out, "%6.2f%%             %5d/%-5d   %s\n", 100*float64(f.hits)/float64(f.total), f.hits, f.total, name)
		var missed []location
		for loc, c := range f.blocks {
			if !c.hit {
				missed = append(missed, loc)
			}
		}
		slices.SortFunc(missed, func(a, b location) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.startCol, b.startCol), cmp.Compare(a.end, b.end), cmp.Compare(a.endCol, b.endCol))
		})
		for _, b := range missed {
			fmt.Fprintf(out, "  missed                         %s:%d.%d-%d.%d\n", name, b.start, b.startCol, b.end, b.endCol)
		}
	}
	fmt.Fprintf(out, "Exercised %d of %d statements in changed blocks. Files without a profile: %d\n", hits, total, missing)
	if strict && (hits != total || missing != 0) {
		return errors.New("incomplete coverage")
	}
	return nil
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("changecheck", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() { fmt.Fprint(out, usage) }
	base := fs.String("base", "origin/main", "")
	strict := fs.Bool("require-full", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || *base == "" || strings.HasPrefix(*base, "-") {
		return errors.New("expected a base revision and a Go coverage profile")
	}
	profile, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer profile.Close()
	cmd := exec.Command("git", "-c", "core.quotePath=false", "diff", "--merge-base", "--no-ext-diff", "--no-textconv", "--no-renames", "--diff-filter=AM", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", "-U0", *base, "--", "*.go", ":(exclude)*_test.go")
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("diff from %q: %w (fetch the base and its history first)", *base, err)
	}
	files, err := changed(data)
	if err != nil {
		return err
	}
	if err := files.read(profile); err != nil {
		return err
	}
	return files.report(out, *strict)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "changecheck:", err)
		os.Exit(1)
	}
}
