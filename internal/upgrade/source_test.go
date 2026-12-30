package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"gust/internal/store"
)

const testTag = "v0.10.1"
const testCommit = "1234567890123456789012345678901234567890"

func TestBuildRecord(t *testing.T) {
	info := debug.BuildInfo{Path: "gust/cmd/gust", Main: debug.Module{Path: "gust", Version: testTag}, Settings: []debug.BuildSetting{
		{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: testCommit}, {Key: "vcs.modified", Value: "false"},
		{Key: "GOOS", Value: runtime.GOOS}, {Key: "GOARCH", Value: runtime.GOARCH},
		{Key: "CGO_ENABLED", Value: "0"}, {Key: "-trimpath", Value: "true"}, {Key: "-tags", Value: "gustshim"},
	}}
	if err := checkBuild(&info, testTag, testCommit); err != nil {
		t.Fatal(err)
	}
	for i := range info.Settings {
		original := info.Settings[i]
		info.Settings[i].Value = "wrong"
		if err := checkBuild(&info, testTag, testCommit); err == nil {
			t.Fatalf("accepted incorrect %s", original.Key)
		}
		info.Settings[i] = original
	}
	if err := checkBuild(&info, testTag, strings.Repeat("0", 40)); err == nil {
		t.Fatal("accepted wrong commit")
	}
	if err := checkBuild(&info, "v0.11.0", testCommit); err == nil {
		t.Fatal("accepted wrong version")
	}
	info.Main.Version = "v0.1.0"
	info.Settings = info.Settings[:len(info.Settings)-1]
	if err := checkBuild(&info, "v0.1.0", ""); err != nil {
		t.Fatal("first release had no embedded shim", err)
	}
	info.Path = "other/cmd/gust"
	if err := checkBuild(&info, "v0.1.0", ""); err == nil {
		t.Fatal("accepted another program")
	}
}

func TestManifest(t *testing.T) {
	name := filename(testTag)
	hash := store.Sum([]byte("payload"))
	line := hash + "  " + name + "\n"
	if got, err := checksum([]byte(hash+"  build-info.json\n"+line), name); err != nil || got != hash {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", line + line, "garbage\n" + line, hash + " " + name + "\n", hash + "  ../" + name + "\n", line + "invalid\n", line + hash + "  *" + name + "\n", strings.ToUpper(hash) + "  " + name + "\n"} {
		if _, err := checksum([]byte(bad), name); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// The only gh in PATH is a local recorder. Reject any endpoint, credential
// exposure or requested media type outside the updater's private contract.
func fakeGitHub(t *testing.T, tag string, data []byte, commit string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("UPGRADE_FIXTURE", dir)
	t.Setenv("GH_DEBUG", "api")
	t.Setenv("GUST_PRIVATE_TEST", "do not forward")
	t.Setenv("GH_TOKEN", "fake")
	t.Setenv("GITHUB_TOKEN", "")
	put(t, filepath.Join(dir, "gh"), []byte(`#!/bin/sh
set -eu
test -z "${GH_DEBUG-}${GUST_PRIVATE_TEST-}"
test "$GH_PROMPT_DISABLED" = 1
test "$GH_TOKEN" = fake
test "$#" = 6
test "$1 $2 $3 $4" = "api --hostname github.com -H"
cd "$UPGRADE_FIXTURE"
echo "$6" >> calls
case "$6" in
  /repositories/1518197283/releases/latest|/repositories/1518197283/releases/tags/v*)
    test "$5" = 'Accept: application/vnd.github+json'
    file=metadata ;;
  /repositories/1518197283/commits/v*)
    test "$5" = 'Accept: application/vnd.github.sha'
    file=commit ;;
  /repositories/1518197283/releases/assets/40|/repositories/1518197283/releases/assets/41)
    test "$5" = 'Accept: application/octet-stream'
    file=${6##*/} ;;
  *) exit 90 ;;
esac
if test -e denied; then
    echo 'sensitive error response' >&2
    echo 'sensitive body'
    exit 1
fi
exec /bin/cat "$file"
`), 0700)
	name := filename(tag)
	manifest := []byte(store.Sum(data) + "  " + name + "\n")
	metadata, err := json.Marshal(map[string]any{"tag_name": tag, "draft": false, "prerelease": false,
		"assets": []asset{
			{ID: 40, Name: "checksums.txt", Digest: "sha256:" + store.Sum(manifest), Size: int64(len(manifest)), State: "uploaded"},
			{ID: 41, Name: name, Digest: "sha256:" + store.Sum(data), Size: int64(len(data)), State: "uploaded"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range map[string][]byte{"metadata": metadata, "40": manifest, "41": data, "commit": []byte(commit + "\n")} {
		put(t, filepath.Join(dir, name), payload, 0600)
	}
	return dir
}

func TestPrivateSource(t *testing.T) {
	dir := fakeGitHub(t, testTag, []byte("synthetic payload"), testCommit)
	r, err := githubRelease(t.Context(), testTag)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.verified(t.Context()); err == nil || !strings.Contains(err.Error(), "Go build record") {
		t.Fatalf("expected rejection of non-Go payload: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "calls"))
	want := "/repositories/1518197283/releases/tags/" + testTag + "\n/repositories/1518197283/releases/assets/40\n/repositories/1518197283/commits/" + testTag + "\n/repositories/1518197283/releases/assets/41\n"
	if err != nil || string(got) != want {
		t.Fatalf("%q, %v", got, err)
	}
	if _, err := githubRelease(t.Context(), "v1.0.0"); err == nil {
		t.Fatal("accepted wrong tag")
	}
	put(t, filepath.Join(dir, "41"), []byte("synthetic payloae"), 0600)
	if _, err := r.verified(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal("accepted damaged binary", err)
	}
	put(t, filepath.Join(dir, "40"), bytes.Repeat([]byte("x"), maxManifest+1), 0600)
	if _, err := r.verified(t.Context()); err == nil {
		t.Fatal("accepted oversized manifest")
	}
	put(t, filepath.Join(dir, "denied"), nil, 0600)
	if _, err := githubRelease(t.Context(), ""); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("exposed response or missed failure", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := githubRelease(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// With curl available, an update must work without the GitHub CLI and must
// not carry a token, a Gust setting or a personal curl configuration.
func TestPublicSource(t *testing.T) {
	dir := fakeGitHub(t, testTag, []byte("public payload"), testCommit)
	put(t, filepath.Join(dir, "curl"), []byte(`#!/bin/sh
set -eu
test "$1" = -q
test -z "${GUST_PRIVATE_TEST-}"
case "$*" in *fake*|*uthorization*) exit 91 ;; esac
for url; do :; done
cd "$UPGRADE_FIXTURE"
echo "$url" >> public
if test -e refused; then exit 22; fi
case "$url" in
  https://api.github.com/repositories/1518197283/releases/latest) file=metadata ;;
  https://api.github.com/repositories/1518197283/commits/v*) file=commit ;;
  https://api.github.com/repositories/1518197283/releases/assets/4[01]) file=${url##*/} ;;
  *) exit 90 ;;
esac
exec /bin/cat "$file"
`), 0700)
	r, err := githubRelease(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.verified(t.Context()); err == nil || !strings.Contains(err.Error(), "Go build record") {
		t.Fatalf("expected rejection of non-Go payload: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "calls")); !os.IsNotExist(err) {
		t.Fatal("used the GitHub CLI although curl worked")
	}
	put(t, filepath.Join(dir, "40"), bytes.Repeat([]byte("x"), maxManifest+1), 0600)
	if _, err := r.verified(t.Context()); !errors.Is(err, errTooLarge) {
		t.Fatal("accepted an oversized response", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "calls")); !os.IsNotExist(err) {
		t.Fatal("retried an oversized response")
	}
	put(t, filepath.Join(dir, "refused"), nil, 0600)
	if _, err := githubRelease(t.Context(), ""); err != nil {
		t.Fatal("did not fall back to the GitHub CLI", err)
	}
	if err := os.Remove(filepath.Join(dir, "gh")); err != nil {
		t.Fatal(err)
	}
	if _, err := githubRelease(t.Context(), ""); err == nil {
		t.Fatal("reported success without a source")
	}
}

func TestRejectBrokenMetadata(t *testing.T) {
	dir := fakeGitHub(t, testTag, []byte("test"), testCommit)
	valid, err := os.ReadFile(filepath.Join(dir, "metadata"))
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{}`, `{"tag_name":"v0.1.0","draft":false,"prerelease":false}`,
		strings.Replace(string(valid), `"draft":false`, `"draft":true`, 1),
		strings.Replace(string(valid), `"prerelease":false`, `"prerelease":true`, 1),
		strings.Replace(string(valid), `"draft":false`, `"draft":null`, 1),
		strings.Replace(string(valid), testTag, testTag+"-rc", 1),
		strings.Replace(string(valid), `"ID":41`, `"ID":40`, 1),
	} {
		put(t, filepath.Join(dir, "metadata"), []byte(body), 0600)
		if _, err := githubRelease(t.Context(), ""); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	good := asset{ID: 1, Name: "checksums.txt", State: "uploaded", Size: 1, Digest: "sha256:" + store.Sum(nil)}
	if _, err := selectAsset([]asset{good, good}, good.Name, maxManifest); err == nil {
		t.Fatal("accepted duplicate")
	}
	for _, edit := range []func(*asset){
		func(a *asset) { a.Size = 0 }, func(a *asset) { a.Size = maxManifest + 1 }, func(a *asset) { a.ID = -1 },
		func(a *asset) { a.State = "new" }, func(a *asset) { a.Digest = "sha256:broken" },
	} {
		a := good
		edit(&a)
		if _, err := selectAsset([]asset{a}, good.Name, maxManifest); err == nil {
			t.Fatal(a)
		}
	}
}
