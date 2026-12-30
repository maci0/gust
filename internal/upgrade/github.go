package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gust/internal/report"
	"gust/internal/store"
)

var errTooLarge = errors.New("GitHub response exceeds its size limit")

// Only the repository ID, a validated tag or an asset ID may be part of a
// request path. Never follow a URL from a release document.
const repository = "/repositories/1518197283/"

var revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

type bounded struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if int64(len(p)) > b.limit-int64(b.buf.Len()) {
		b.exceeded = true
		return 0, errors.New("response exceeds its size limit")
	}
	return b.buf.Write(p)
}

// api reads one public endpoint with curl. A signed-in GitHub CLI is the
// fallback for a missing curl, a private fork or an exhausted rate limit.
func api(ctx context.Context, path, accept string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var failure error
	for _, tool := range []string{"curl", "gh"} {
		exe, err := exec.LookPath(tool)
		if err != nil || !filepath.IsAbs(exe) {
			continue
		}
		data, err := request(ctx, tool, exe, path, accept, limit)
		if err == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errTooLarge) {
			return nil, err
		}
		failure = err
	}
	if failure == nil {
		return nil, report.New("not_found", "Install curl, or use --from with downloaded files", "curl is not installed")
	}
	// Responses and diagnostics can contain account or proxy details.
	return nil, report.New("network", "Check the tag and the network, then try again", "cannot read the Gust release")
}

func request(ctx context.Context, tool, exe, path, accept string, limit int64) ([]byte, error) {
	var args []string
	if tool == "curl" {
		// Ignore personal curl settings. Send no account or machine details.
		args = []string{"-q", "--fail", "--silent", "--location", "--max-redirs", "5", "--proto", "=https",
			"--connect-timeout", "15", "--max-filesize", strconv.FormatInt(limit, 10), "--user-agent", "gust",
			"--header", "Accept: " + accept, "https://api.github.com" + path}
	} else {
		args = []string{"api", "--hostname", "github.com", "-H", "Accept: " + accept, path}
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	// Keep the CLI out of any current checkout. Disable prompts, pagers,
	// debug logs and unrelated background checks. gh handles authentication.
	cmd.Dir = "/"
	cmd.WaitDelay = 2 * time.Second
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GUST_") || (strings.HasPrefix(key, "GH_") && key != "GH_TOKEN" && key != "GH_CONFIG_DIR") {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_PAGER=cat")
	buf := bounded{limit: limit}
	cmd.Stdout = &buf
	err := cmd.Run()
	if buf.exceeded {
		return nil, errTooLarge
	}
	return buf.buf.Bytes(), err
}

func githubRelease(ctx context.Context, tag string) (release, error) {
	endpoint := "releases/latest"
	if tag != "" {
		endpoint = "releases/tags/" + tag
	}
	raw, err := api(ctx, repository+endpoint, "application/vnd.github+json", maxMetadata)
	if err != nil {
		return release{}, err
	}
	var doc struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease *bool
		Assets            []asset
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Draft == nil || *doc.Draft || doc.Prerelease == nil || *doc.Prerelease {
		return release{}, errors.New("expected a published stable GitHub release")
	}
	if _, ok := version(doc.Tag); !ok || (tag != "" && tag != doc.Tag) {
		return release{}, errors.New("invalid or mismatched release tag")
	}
	binary, err := selectAsset(doc.Assets, filename(doc.Tag), maxBinary)
	if err != nil {
		return release{}, err
	}
	manifest, err := selectAsset(doc.Assets, "checksums.txt", maxManifest)
	if err != nil {
		return release{}, err
	}
	if binary.ID == manifest.ID {
		return release{}, errors.New("duplicate release asset ID")
	}
	return release{tag: doc.Tag, binary: binary, manifest: manifest}, nil
}

func selectAsset(assets []asset, name string, limit int64) (asset, error) {
	var item asset
	for _, a := range assets {
		if a.Name != name {
			continue
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || !store.ValidHash(digest) || a.ID <= 0 || item.ID != 0 || a.Size <= 0 || a.Size > limit || a.State != "uploaded" {
			return asset{}, fmt.Errorf("invalid or duplicate GitHub asset %s", name)
		}
		item = a
	}
	if item.ID == 0 {
		return asset{}, fmt.Errorf("release is missing %s", name)
	}
	return item, nil
}

func (a asset) download(ctx context.Context) ([]byte, error) {
	data, err := api(ctx, repository+"releases/assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream", a.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != a.Size || "sha256:"+store.Sum(data) != a.Digest {
		return nil, fmt.Errorf("GitHub size or SHA-256 mismatch for %s", a.Name)
	}
	return data, nil
}

func tagCommit(ctx context.Context, tag string) (string, error) {
	b, err := api(ctx, repository+"commits/"+tag, "application/vnd.github.sha", 128)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(b))
	if !revisionPattern.MatchString(sha) {
		return "", errors.New("invalid release commit from GitHub")
	}
	return sha, nil
}
