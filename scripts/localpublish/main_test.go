package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeAPI implements http.RoundTripper directly. No sockets or credentials
// are needed, and every request must use the numeric API route.
type fakeAPI struct {
	t       *testing.T
	c       candidate
	current release
	writes  []string
	fail    string
	refs    int
}

func fixture(t *testing.T) (*fakeAPI, *github) {
	t.Helper()
	api := &fakeAPI{t: t}
	api.c = candidate{tag: "v0.2.0", commit: strings.Repeat("1", 40), main: strings.Repeat("2", 40), tagObject: strings.Repeat("3", 40), notes: "### Added\n\n- Feature", data: map[string][]byte{}}
	for _, name := range []string{"build-info.json", "checksums.txt", "gust_0.2.0_linux_amd64"} {
		body := []byte("contents of " + name)
		api.c.data[name] = body
		api.c.files = append(api.c.files, asset{name, int64(len(body)), fmt.Sprintf("sha256:%x", sha256.Sum256(body)), "uploaded"})
	}
	return api, newGitHub("101", "synthetic-test-token", api)
}

func (f *fakeAPI) draft(files int) {
	f.current = release{ID: 88, Tag: f.c.tag, Name: "Gust " + f.c.tag, Body: f.c.notes, Draft: true, Assets: slices.Clone(f.c.files[:files])}
}

func (f *fakeAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	t := f.t
	t.Helper()
	path, ok := strings.CutPrefix(req.URL.Path, "/repositories/101")
	if !ok || req.URL.Scheme != "https" || req.Header.Get("Authorization") != "Bearer synthetic-test-token" {
		t.Fatal("incorrect path, scheme or authentication")
	}
	host := "api.github.com"
	if path == "/releases/88/assets" {
		host = "uploads.github.com"
	}
	if req.URL.Host != host {
		t.Fatalf("expected %s, got %s", host, req.URL.Host)
	}
	if req.Method != "GET" {
		if f.current.ID != 0 && !f.current.Draft {
			t.Fatal("tried to modify a published release")
		}
		f.writes = append(f.writes, req.Method+" "+req.URL.RequestURI())
	}
	res := httptest.NewRecorder()
	if f.fail == "redirect" {
		res.Header().Set("Location", "https://another.invalid/leak")
		res.WriteHeader(http.StatusFound)
		fmt.Fprint(res, "synthetic-test-token")
		return res.Result(), nil
	}
	respond := func(v any) {
		if err := json.NewEncoder(res).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	switch req.Method + " " + path {
	case "GET /git/ref/heads/main":
		sha := f.c.main
		if f.fail == "different main" {
			sha = sha[:12]
		}
		respond(map[string]any{"object": map[string]string{"sha": sha}})
	case "GET /git/ref/tags/v0.2.0":
		f.refs++
		sha := f.c.tagObject
		if f.fail == "different tag" || (f.fail == "retag" && f.refs > 1) {
			sha = f.c.commit
		}
		respond(map[string]any{"object": map[string]string{"sha": sha}})
	case "GET /releases":
		list := []release{}
		if f.current.ID != 0 {
			list = append(list, f.current)
		}
		if f.fail == "duplicate tag" {
			list = append(list, f.current)
		}
		if f.fail == "page two" && req.URL.Query().Get("page") == "1" {
			list = make([]release, 100)
		}
		respond(list)
	case "POST /releases":
		var fields struct {
			Tag        string `json:"tag_name"`
			Target     string `json:"target_commitish"`
			Name, Body string
			Draft      bool
		}
		if err := json.NewDecoder(req.Body).Decode(&fields); err != nil {
			t.Fatal(err)
		}
		if !fields.Draft || fields.Target != f.c.commit || fields.Tag != f.c.tag || fields.Name != "Gust "+f.c.tag || fields.Body != f.c.notes || f.current.ID != 0 {
			t.Fatal("missing or incorrect draft fields")
		}
		f.draft(0)
		respond(f.current)
	case "GET /releases/88":
		respond(f.current)
	case "POST /releases/88/assets":
		name := req.URL.Query().Get("name")
		payload, err := io.ReadAll(req.Body)
		if err != nil || !bytes.Equal(payload, f.c.data[name]) || req.Header.Get("Content-Type") != "application/octet-stream" || req.ContentLength != int64(len(payload)) {
			t.Fatal("incorrect upload payload")
		}
		want := f.c.files[len(f.current.Assets)]
		if want.Name != name {
			t.Fatalf("expected %s, received %s", want.Name, name)
		}
		if f.fail == "bad digest" {
			want.Digest = ""
		}
		if f.fail != "stale" {
			f.current.Assets = append(f.current.Assets, want)
		}
		respond(want)
	case "PATCH /releases/88":
		var fields map[string]bool
		if err := json.NewDecoder(req.Body).Decode(&fields); err != nil {
			t.Fatal(err)
		}
		if draft, ok := fields["draft"]; !ok || draft || len(fields) != 1 || len(f.current.Assets) != len(f.c.files) || f.refs < 2 {
			t.Fatal("premature or incorrect publication")
		}
		f.current.Draft = false
		respond(f.current)
	default:
		t.Fatalf("unexpected request %s %s", req.Method, path)
	}
	return res.Result(), nil
}

func TestPublishAndVerify(t *testing.T) {
	f, g := fixture(t)
	if err := g.run(t.Context(), f.c, "dry-run"); err != nil || len(f.writes) != 0 {
		t.Fatalf("dry run: %v", err)
	}
	if err := g.run(t.Context(), f.c, "verify"); err == nil || len(f.writes) != 0 {
		t.Fatal("accepted missing release")
	}
	f.refs = 0
	if err := g.run(t.Context(), f.c, "publish"); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /repositories/101/releases"}
	for _, file := range f.c.files {
		want = append(want, "POST /repositories/101/releases/88/assets?name="+file.Name)
	}
	want = append(want, "PATCH /repositories/101/releases/88")
	if !slices.Equal(f.writes, want) || f.current.Draft {
		t.Fatalf("unexpected publication: %v", f.writes)
	}
	for _, mode := range []string{"verify", "publish", "dry-run"} {
		if err := g.run(t.Context(), f.c, mode); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
	}
}

func TestResumeDraft(t *testing.T) {
	f, g := fixture(t)
	f.draft(2)
	f.fail = "page two"
	if err := g.run(t.Context(), f.c, "verify"); err == nil {
		t.Fatal("accepted unpublished draft")
	}
	if err := g.run(t.Context(), f.c, "dry-run"); err != nil || len(f.writes) > 0 {
		t.Fatalf("dry run: %v", err)
	}
	if err := g.run(t.Context(), f.c, "publish"); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 2 || !strings.HasSuffix(f.writes[0], f.c.files[2].Name) {
		t.Fatal("expected only the missing upload")
	}
}

func TestAbortWithoutPublishing(t *testing.T) {
	for _, problem := range []string{"different main", "different tag", "duplicate tag", "retag", "redirect", "stale", "bad digest", "unexpected asset", "wrong size", "incomplete release", "wrong notes", "wrong state", "duplicate asset"} {
		t.Run(problem, func(t *testing.T) {
			f, g := fixture(t)
			f.draft(1)
			f.fail = problem
			switch problem {
			case "unexpected asset":
				f.current.Assets[0].Name = "extra"
			case "wrong size":
				f.current.Assets[0].Size++
			case "incomplete release":
				f.current.Draft = false
			case "wrong notes":
				f.current.Body = "changed"
			case "wrong state":
				f.current.Assets[0].State = "new"
			case "duplicate asset":
				f.current.Assets = append(f.current.Assets, f.current.Assets[0])
			}
			err := g.run(t.Context(), f.c, "publish")
			if err == nil || strings.Contains(err.Error(), "synthetic-test-token") {
				t.Fatalf("invalid failure for %s", problem)
			}
			for _, w := range f.writes {
				if strings.HasPrefix(w, "PATCH") {
					t.Fatal("unexpected publication attempt")
				}
			}
			if problem != "retag" && problem != "bad digest" && problem != "stale" && len(f.writes) != 0 {
				t.Fatal("unexpected writes before preflight completed")
			}
		})
	}
}

func TestPrepareUsesVerifier(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "checksums.txt"), "data")
	write(filepath.Join(bin, "go"), `#!/bin/sh
set -eu
test "$1 $2 $3 $4" = 'run ./scripts/release verify v1.0.0'
test -f "$5/checksums.txt"
echo '- Entry'
`)
	write(filepath.Join(bin, "git"), `#!/bin/sh
test "$1 $2" = 'rev-parse --verify' || exit 1
printf '%040d\n' 42
`)
	c, err := prepare(t.Context(), "v1.0.0", dir)
	if err != nil || len(c.files) != 1 || string(c.data["checksums.txt"]) != "data" || c.notes != "- Entry" {
		t.Fatalf("unexpected candidate: %v", err)
	}
	if _, err := prepare(t.Context(), "v1.1.0", dir); err == nil {
		t.Fatal("ignored failed release verification")
	}
}

func TestArgumentGuards(t *testing.T) {
	for _, args := range [][]string{{"--publish", "--dry-run", "100", "v1.0.0", "dir"}, {"owner/repo", "v1.0.0", "dir"}, {"10", "v1.0.0/extra", "dir"}, {"10", "v1.2.3"}} {
		if run(args) == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
