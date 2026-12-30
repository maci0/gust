// Package docs checks the navigation and structure used by Gust's handbook.
package docs

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var link = regexp.MustCompile(`\]\(([^) ]+)\)`)
var title = regexp.MustCompile(`(?m)^#+ (.+)$`)
var punctuation = regexp.MustCompile("[^a-z0-9_ -]")

func withoutCode(text string) string {
	var out strings.Builder
	inCode := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if !inCode {
			out.WriteString(line + "\n")
		}
	}
	return out.String()
}

func hasAnchor(data, name string) bool {
	for _, match := range title.FindAllStringSubmatch(withoutCode(data), -1) {
		s := punctuation.ReplaceAllString(strings.ToLower(match[1]), "")
		if strings.ReplaceAll(s, " ", "-") == name {
			return true
		}
	}
	return false
}

func TestHandbook(t *testing.T) {
	idx := read(t, "INDEX.md")
	pages := []string{"../AGENTS.md", "../README.md", "../CHANGELOG.md", "../RELEASES.md"}
	if err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		pages = append(pages, path)
		if path != "INDEX.md" && !strings.Contains(idx, "]("+path+")") {
			t.Errorf("%s missing from docs/INDEX.md", path)
		}
		raw := read(t, path)
		parts := strings.SplitN(raw, "---\n", 3)
		if len(parts) != 3 || parts[0] != "" {
			t.Errorf("%s needs YAML front matter", path)
			return nil
		}
		for _, key := range []string{"kind", "topic", "audience"} {
			if !regexp.MustCompile("(?m)^" + key + ": [^\\s]").MatchString(parts[1]) {
				t.Errorf("%s needs %s", path, key)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range pages {
		data := read(t, path)
		if strings.Count(data, "```")%2 != 0 {
			t.Errorf("%s has an unclosed fence", path)
		}
		for _, m := range link.FindAllStringSubmatch(withoutCode(data), -1) {
			target, anchor, _ := strings.Cut(m[1], "#")
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			dst := path
			if target != "" {
				dst = filepath.Join(filepath.Dir(path), target)
			}
			st, err := os.Stat(dst)
			if err != nil {
				t.Errorf("%s: broken link to %s", path, m[1])
				continue
			}
			if anchor != "" && !st.IsDir() && strings.HasSuffix(dst, ".md") && !hasAnchor(read(t, dst), anchor) {
				t.Errorf("%s: missing heading in %s", path, m[1])
			}
		}
	}
}

func TestCopyableExamples(t *testing.T) {
	data := read(t, "../README.md")
	if !strings.HasPrefix(strings.SplitN(data, "\n## ", 2)[1], "Quick start\n") {
		t.Fatal("the first README section must be Quick start")
	}
	for i, block := range strings.Split(data, "```") {
		if i%2 == 0 {
			continue
		}
		for line := range strings.SplitSeq(block, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				t.Errorf("comment in command block: %s", line)
			}
		}
	}
}
