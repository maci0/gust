package upgrade

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"

	"gust/internal/report"
	"gust/internal/store"
)

const (
	maxMetadata = 2 << 20
	maxManifest = 64 << 10
	maxBinary   = 128 << 20
)

type asset struct {
	ID     int64
	Size   int64
	Name   string
	Digest string
	State  string
}

type release struct {
	dir, tag         string
	binary, manifest asset
}

func resolve(ctx context.Context, o options) (release, error) {
	if err := ctx.Err(); err != nil {
		return release{}, err
	}
	if o.dir != "" {
		return release{dir: o.dir, tag: o.tag, binary: asset{Name: filename(o.tag)}, manifest: asset{Name: "checksums.txt"}}, nil
	}
	return githubRelease(ctx, o.tag)
}

func (r release) read(ctx context.Context, a asset, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.dir == "" {
		return a.download(ctx)
	}
	// Only a locally generated basename reaches the filesystem. Refuse
	// symbolic links (including dangling ones), devices and pipes.
	path := filepath.Join(r.dir, a.Name)
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil, fmt.Errorf("expected a nonempty regular file of at most %d bytes for %s", limit, a.Name)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !unchanged(st, f.Stat) {
		return nil, fmt.Errorf("local asset %s changed", a.Name)
	}
	data := make([]byte, st.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	if !unchanged(st, f.Stat) {
		return nil, fmt.Errorf("local asset %s changed", a.Name)
	}
	return data, nil
}

// The release tool emits lowercase SHA-256, two spaces and one basename.
// Reject ambiguous listings, even if the first matching line looks right.
func checksum(data []byte, name string) (string, error) {
	entries := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		sum, file, ok := strings.Cut(line, "  ")
		if !ok || !store.ValidHash(sum) || file == "" || strings.ContainsAny(file, " \t\r/\\\x00") ||
			strings.HasPrefix(file, "*") || entries[file] != "" {
			return "", errors.New("invalid or duplicate entry in checksums.txt")
		}
		entries[file] = sum
	}
	if entries[name] == "" {
		return "", fmt.Errorf("checksums.txt has no entry for %s", name)
	}
	return entries[name], nil
}

func (r release) verified(ctx context.Context) ([]byte, error) {
	manifest, err := r.read(ctx, r.manifest, maxManifest)
	if err != nil {
		return nil, err
	}
	digest, err := checksum(manifest, r.binary.Name)
	if err != nil {
		return nil, err
	}
	var commit string
	if r.dir == "" {
		if r.binary.Digest != "sha256:"+digest {
			return nil, errors.New("GitHub asset digest differs from checksums.txt")
		}
		commit, err = tagCommit(ctx, r.tag)
		if err != nil {
			return nil, err
		}
	}
	data, err := r.read(ctx, r.binary, maxBinary)
	if err != nil {
		return nil, err
	}
	if store.Sum(data) != digest {
		return nil, fmt.Errorf("SHA-256 mismatch for %s", r.binary.Name)
	}
	// Read build information as data. Never execute a prospective upgrade.
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("release executable has no readable Go build record")
	}
	if err := checkBuild(info, r.tag, commit); err != nil {
		return nil, err
	}
	return data, nil
}

// checked labels every failure to obtain or verify the files.
func (r release) checked(ctx context.Context) ([]byte, error) {
	data, err := r.verified(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return nil, report.As("not_found", "Put the binary and its checksums.txt in one directory", err)
	}
	return data, report.As("verification", "The installed version was not changed. Download the release again", err)
}

func checkBuild(info *debug.BuildInfo, tag, commit string) error {
	if info.Path != "gust/cmd/gust" || info.Main.Path != "gust" || info.Main.Version != tag {
		return fmt.Errorf("expected a Gust %s release executable", tag)
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	if !revisionPattern.MatchString(settings["vcs.revision"]) || (commit != "" && settings["vcs.revision"] != commit) {
		return errors.New("release executable does not match the Git commit")
	}
	if settings["GOOS"] != runtime.GOOS || settings["GOARCH"] != runtime.GOARCH ||
		settings["-trimpath"] != "true" || settings["CGO_ENABLED"] != "0" ||
		settings["vcs.modified"] != "false" || settings["vcs"] != "git" ||
		(tag != "v0.1.0" && settings["-tags"] != "gustshim") {
		return fmt.Errorf("unexpected release build settings for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return nil
}
