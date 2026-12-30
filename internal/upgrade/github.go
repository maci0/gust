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

	"gust/internal/store"
)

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

func api(ctx context.Context, path, accept string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	gh, err := exec.LookPath("gh")
	if err != nil || !filepath.IsAbs(gh) {
		return nil, errors.New("install the GitHub CLI on PATH and sign in with gh auth login")
	}
	cmd := exec.CommandContext(ctx, gh, "api", "--hostname", "github.com", "-H", "Accept: "+accept, repository+path)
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
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if buf.exceeded {
			return nil, errors.New("GitHub response exceeds its size limit")
		}
		// gh stderr and response bodies may contain sensitive details.
		return nil, errors.New("cannot read the Gust release. Check the tag, the network and gh auth status")
	}
	return buf.buf.Bytes(), nil
}

func githubRelease(ctx context.Context, tag string) (release, error) {
	endpoint := "releases/latest"
	if tag != "" {
		endpoint = "releases/tags/" + tag
	}
	raw, err := api(ctx, endpoint, "application/vnd.github+json", maxMetadata)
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
	data, err := api(ctx, "releases/assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream", a.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != a.Size || "sha256:"+store.Sum(data) != a.Digest {
		return nil, fmt.Errorf("GitHub size or SHA-256 mismatch for %s", a.Name)
	}
	return data, nil
}

func tagCommit(ctx context.Context, tag string) (string, error) {
	b, err := api(ctx, "commits/"+tag, "application/vnd.github.sha", 128)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(b))
	if !revisionPattern.MatchString(sha) {
		return "", errors.New("invalid release commit from GitHub")
	}
	return sha, nil
}
