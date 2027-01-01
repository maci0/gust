package traditional

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Recursive builds nest a few levels. Only a wrapper that leads back to
// itself gets this far.
const maxDepth = 40
const depthEnv = "GUST_INTERNAL_DEPTH"

// Enter counts how many Gust processes run inside each other.
func Enter(tool string) error {
	depth, _ := strconv.Atoi(os.Getenv(depthEnv))
	if depth >= maxDepth {
		return fmt.Errorf("%s on PATH runs itself through Gust again and again. Put the real %s first on PATH", tool, tool)
	}
	return os.Setenv(depthEnv, strconv.Itoa(depth+1))
}

// gustCall matches a command that runs one of the tools through Gust. A path
// such as /home/me/gust/cc is no call.
func gustCall(tools []string) *regexp.Regexp {
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = regexp.QuoteMeta(tool)
	}
	return regexp.MustCompile(`\bgust["']?[ \t]+(["']?(-|__)\S*[ \t]+)*["']?(` + strings.Join(names, "|") + `)(["'\s]|$)`)
}

var compilerCall = gustCall(append(append([]string{}, compilers...), "filcc", "fil++"))

// CompilerRunsGust recognizes this executable and scripts such as a cc that
// runs "gust cc". They take Gust's route themselves.
func CompilerRunsGust(path string) bool { return runsGust(path, compilerCall) }

func runsGust(path string, call *regexp.Regexp) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if self, err := os.Executable(); err == nil {
		if other, err := os.Stat(self); err == nil && os.SameFile(info, other) {
			return true
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 2)
	if _, err := io.ReadFull(f, head); err != nil || !bytes.Equal(head, []byte("#!")) {
		return false
	}
	text, err := io.ReadAll(io.LimitReader(f, 64<<10))
	return err == nil && call.Match(text)
}

// Lookup finds the tool a user means by "gust TOOL". A wrapper on PATH that
// runs Gust would come back here forever, so the tool behind it is used.
func Lookup(name string) (string, error) {
	resolved, err := lookup(name)
	if err != nil || filepath.Base(name) != name {
		return resolved, err
	}
	call := gustCall([]string{name})
	if !runsGust(resolved, call) {
		return resolved, nil
	}
	for _, dir := range filepath.SplitList(cleanPath()) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil && !runsGust(path, call) {
			return path, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}
