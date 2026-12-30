// Command localpublish uploads verified Gust release assets from a clean tagged
// checkout when hosted builds are unavailable. Dry-run is the default.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	State  string `json:"state"`
}

type release struct {
	ID         int64   `json:"id"`
	Tag        string  `json:"tag_name"`
	Name       string  `json:"name"`
	Body       string  `json:"body"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type candidate struct {
	tag, commit, tagObject, main, notes string
	files                               []asset
	data                                map[string][]byte
}

func prepare(ctx context.Context, tag, dir string) (candidate, error) {
	c := candidate{tag: tag, data: map[string][]byte{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return c, err
	}
	if len(entries) == 0 {
		return c, errors.New("empty release directory")
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return c, errors.New("release directory must contain regular files only")
		}
	}
	// Keep the bytes private and fixed from verification through final upload.
	tmp, err := os.MkdirTemp("", "gust-publish-")
	if err != nil {
		return c, err
	}
	defer os.RemoveAll(tmp)
	if err := os.CopyFS(tmp, os.DirFS(dir)); err != nil {
		return c, err
	}
	cmd := exec.CommandContext(ctx, "go", "run", "./scripts/release", "verify", tag, tmp)
	cmd.Stderr = os.Stderr
	notes, err := cmd.Output()
	if err != nil {
		return c, fmt.Errorf("local release verification: %w", err)
	}
	c.notes = strings.TrimSpace(string(notes))
	if c.notes == "" {
		return c, errors.New("missing release notes")
	}
	for _, ref := range []struct {
		name  string
		value *string
	}{
		{"HEAD", &c.commit}, {"refs/tags/" + tag, &c.tagObject}, {"refs/remotes/origin/main", &c.main},
	} {
		out, err := exec.CommandContext(ctx, "git", "rev-parse", "--verify", ref.name).Output()
		if err != nil {
			return c, fmt.Errorf("resolve %s: %w", ref.name, err)
		}
		*ref.value = strings.TrimSpace(string(out))
		if !fullSHA.MatchString(*ref.value) {
			return c, fmt.Errorf("invalid object ID for %s", ref.name)
		}
	}
	files, err := os.ReadDir(tmp)
	if err != nil {
		return c, err
	}
	for _, entry := range files {
		name := entry.Name()
		data, err := os.ReadFile(filepath.Join(tmp, name))
		if err != nil {
			return c, err
		}
		c.data[name] = data
		c.files = append(c.files, asset{name, int64(len(data)), fmt.Sprintf("sha256:%x", sha256.Sum256(data)), "uploaded"})
	}
	return c, nil
}

type github struct {
	id, token string
	client    *http.Client
}

func newGitHub(id, token string, transport http.RoundTripper) *github {
	return &github{id, token, &http.Client{
		Timeout:   90 * time.Second,
		Transport: transport,
		// Never forward credentials to a location supplied by a response.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Both API hosts accept numeric repository paths. Ignore URL fields in API
// responses. Report only request status, never headers, credentials or bodies.
func (g *github) request(ctx context.Context, method, path string, payload any, result any) error {
	host, kind := "api.github.com", "application/json"
	var body []byte
	if upload, ok := payload.([]byte); ok {
		body = upload
		host, kind = "uploads.github.com", "application/octet-stream"
	} else if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	endpoint := "https://" + host + "/repositories/" + g.id + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid GitHub request")
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "gust-release")
	if payload != nil {
		req.Header.Set("Content-Type", kind)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s failed to reach GitHub", method, path)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s returned HTTP %d", method, path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(result); err != nil {
		return fmt.Errorf("invalid GitHub response for %s %s", method, path)
	}
	return nil
}

func (g *github) refs(ctx context.Context, c candidate) error {
	for _, ref := range []struct{ path, sha string }{
		{"heads/main", c.main}, {"tags/" + c.tag, c.tagObject},
	} {
		var res struct{ Object struct{ SHA string } }
		if err := g.request(ctx, "GET", "/git/ref/"+ref.path, nil, &res); err != nil {
			return err
		}
		if res.Object.SHA != ref.sha {
			return fmt.Errorf("remote %s differs from the verified local ref", ref.path)
		}
	}
	return nil
}

func (g *github) find(ctx context.Context, tag string) (int64, error) {
	// The by-tag endpoint can miss drafts. Inspect all accessible releases
	// before creating a draft or resuming an interrupted upload.
	var id int64
	for page := 1; page <= 100; page++ {
		var list []release
		path := fmt.Sprintf("/releases?per_page=100&page=%d", page)
		if err := g.request(ctx, "GET", path, nil, &list); err != nil {
			return 0, err
		}
		for _, r := range list {
			if r.Tag == tag {
				if id != 0 || r.ID <= 0 {
					return 0, errors.New("ambiguous release records")
				}
				id = r.ID
			}
		}
		if len(list) < 100 {
			return id, nil
		}
	}
	return 0, errors.New("too many releases to check safely")
}

func (c candidate) check(r release) ([]asset, error) {
	body := strings.TrimSpace(strings.ReplaceAll(r.Body, "\r\n", "\n"))
	if r.Tag != c.tag || r.Name != "Gust "+c.tag || r.Prerelease || body != c.notes {
		return nil, errors.New("existing release differs from verified tag, title or notes")
	}
	expected := make(map[string]asset, len(c.files))
	for _, f := range c.files {
		expected[f.Name] = f
	}
	for _, got := range r.Assets {
		want, ok := expected[got.Name]
		if !ok {
			return nil, errors.New("unexpected or duplicate GitHub asset")
		}
		if got != want {
			return nil, fmt.Errorf("GitHub asset %s has a different size, digest or state", want.Name)
		}
		delete(expected, got.Name)
	}
	var missing []asset
	for _, f := range c.files {
		if _, ok := expected[f.Name]; ok {
			missing = append(missing, f)
		}
	}
	if !r.Draft && len(missing) > 0 {
		return nil, errors.New("published release is incomplete and cannot be changed")
	}
	return missing, nil
}

func (g *github) run(ctx context.Context, c candidate, mode string) error {
	if mode != "verify" && mode != "dry-run" && mode != "publish" {
		return errors.New("invalid release mode")
	}
	if err := g.refs(ctx, c); err != nil {
		return err
	}
	id, err := g.find(ctx, c.tag)
	if err != nil {
		return err
	}
	if id == 0 {
		switch mode {
		case "verify":
			return errors.New("no published release for this tag")
		case "dry-run":
			fmt.Printf("%s would create a draft, upload %d verified files and publish\n", c.tag, len(c.files))
			return nil
		}
		fields := map[string]any{"tag_name": c.tag, "name": "Gust " + c.tag, "body": c.notes, "target_commitish": c.commit, "draft": true}
		var draft release
		if err := g.request(ctx, "POST", "/releases", fields, &draft); err != nil {
			return err
		}
		if !draft.Draft || draft.ID <= 0 || draft.Tag != c.tag {
			return errors.New("draft creation failed")
		}
		id = draft.ID
	}
	path := "/releases/" + strconv.FormatInt(id, 10)
	// Re-read before every write, so a retry only fills missing files. Never
	// replace an existing asset or write to an already published release.
	remaining := len(c.files) + 1
	for {
		var current release
		if err := g.request(ctx, "GET", path, nil, &current); err != nil {
			return err
		}
		if current.ID != id {
			return errors.New("release ID changed")
		}
		missing, err := c.check(current)
		if err != nil {
			return err
		}
		if !current.Draft {
			fmt.Printf("Verified %s release %d and %d published files\n", c.tag, id, len(c.files))
			return nil
		}
		switch mode {
		case "verify":
			return errors.New("release is still a draft")
		case "dry-run":
			fmt.Printf("%s would resume draft %d, upload %d missing files and publish\n", c.tag, id, len(missing))
			return nil
		}
		if len(missing) >= remaining {
			return errors.New("GitHub did not record the last update")
		}
		remaining = len(missing)
		if len(missing) == 0 {
			if err := g.refs(ctx, c); err != nil {
				return err
			}
			var published release
			if err := g.request(ctx, "PATCH", path, map[string]bool{"draft": false}, &published); err != nil {
				return err
			}
			if published.ID != id || published.Draft {
				return errors.New("draft was not published")
			}
			continue
		}
		next := missing[0]
		var uploaded asset
		if err := g.request(ctx, "POST", path+"/assets?name="+url.QueryEscape(next.Name), c.data[next.Name], &uploaded); err != nil {
			return err
		}
		if uploaded != next {
			return fmt.Errorf("GitHub did not confirm the content of %s", next.Name)
		}
		fmt.Println("Uploaded", next.Name)
	}
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

func run(args []string) error {
	flags := flag.NewFlagSet("localpublish", flag.ContinueOnError)
	dry := flags.Bool("dry-run", false, "inspect verified files and remote state without writing (default)")
	publish := flags.Bool("publish", false, "create or resume a draft and publish when complete")
	verify := flags.Bool("verify", false, "require an exact published release without writing")
	flags.Usage = func() {
		fmt.Fprint(os.Stderr, `USAGE
  localpublish [mode] REPOSITORY_ID TAG DIR

MODES
  --dry-run    Check files and preview remote changes (default)
  --publish    Complete and publish a verified draft
  --verify     Require matching published assets without writing

ARGUMENTS
  REPOSITORY_ID    Numeric GitHub repository ID
  TAG              Existing vMAJOR.MINOR.PATCH tag at HEAD
  DIR              Directory produced by the release package command
`)
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 3 || (*publish && *verify) || (*dry && (*publish || *verify)) {
		flags.Usage()
		return errors.New("select one mode and pass three arguments")
	}
	id, tag, dir := flags.Arg(0), flags.Arg(1), flags.Arg(2)
	if !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(id) {
		return errors.New("expected a numeric GitHub repository ID")
	}
	if !regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(tag) {
		return errors.New("expected vMAJOR.MINOR.PATCH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c, err := prepare(ctx, tag, dir)
	if err != nil {
		return err
	}
	token, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com").Output()
	if err != nil || len(bytes.TrimSpace(token)) == 0 {
		return errors.New("sign in to GitHub CLI first")
	}
	mode := "dry-run"
	if *publish {
		mode = "publish"
	} else if *verify {
		mode = "verify"
	}
	return newGitHub(id, strings.TrimSpace(string(token)), nil).run(ctx, c, mode)
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "localpublish:", err)
		os.Exit(1)
	}
}
