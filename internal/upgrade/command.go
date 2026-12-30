// Package upgrade replaces the installed Gust executable only on request.
package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
)

const help = `USAGE
  gust update [--check] [--version TAG] [--json]
  gust update --from DIR --version TAG [--check] [--json]

OPTIONS
  --check          Inspect the selected release without installing it
  --version TAG    Select vMAJOR.MINOR.PATCH, including an older release
  --from DIR       Read a tagged release from disk without contacting GitHub
  --json           Print one machine-readable result
  -h, --help       Show this page

SOURCE
  Online updates read public GitHub releases with curl. No login is needed.
  A signed-in GitHub CLI is used if curl is missing or refused.
  Use an explicit tag to replace a development build or roll back.

EXAMPLES
  gust update --check                       Check for a newer release
  gust update                               Install the latest stable version
  gust update --version v0.5.0              Select a specific release
  gust update --from dist --version v0.5.0  Use verified local files
`

type options struct {
	tag, dir    string
	check, json bool
}

type result struct {
	Status   string `json:"status"`
	Current  string `json:"current"`
	Revision string `json:"revision"`
	Target   string `json:"target,omitempty"`
	Source   string `json:"source"`
	Asset    string `json:"asset,omitempty"`
	Changed  bool   `json:"changed"`
	Error    string `json:"error,omitempty"`
}

// A version tag doubles as a path component. Reject noncanonical spellings,
// prereleases, build suffixes and overflow before any file or network access.
func version(tag string) ([3]uint64, bool) {
	var value [3]uint64
	raw, ok := strings.CutPrefix(tag, "v")
	parts := strings.SplitN(raw, ".", 4)
	if !ok || len(parts) != len(value) {
		return value, false
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return value, false
		}
		value[i] = n
	}
	return value, true
}

func parse(args []string) (options, error) {
	var o options
	flags := flag.NewFlagSet("gust update", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&o.check, "check", false, "inspect only")
	flags.BoolVar(&o.json, "json", false, "JSON output")
	flags.Func("version", "select a stable release", func(tag string) error {
		if _, ok := version(tag); !ok || o.tag != "" {
			return errors.New("expected one vMAJOR.MINOR.PATCH tag")
		}
		o.tag = tag
		return nil
	})
	flags.Func("from", "local package directory", func(dir string) error {
		if dir == "" || o.dir != "" {
			return errors.New("expected one nonempty directory")
		}
		o.dir = dir
		return nil
	})
	if err := flags.Parse(args); err != nil {
		// A script can put --json after a malformed argument. Keep failures
		// machine-readable even when parsing stopped before that flag.
		o.json = o.json || slices.Contains(args, "--json")
		return o, err
	}
	if flags.NArg() != 0 {
		return o, errors.New("unexpected arguments. See gust update --help")
	}
	if o.dir != "" && o.tag == "" {
		return o, errors.New("--from requires --version vMAJOR.MINOR.PATCH")
	}
	return o, nil
}

func filename(tag string) string {
	return fmt.Sprintf("gust_%s_%s_%s", strings.TrimPrefix(tag, "v"), runtime.GOOS, runtime.GOARCH)
}

func decision(current, target string, modified bool) string {
	have, stable := version("v" + strings.TrimPrefix(current, "v"))
	if !stable || modified {
		return "development"
	}
	want, _ := version(target)
	switch slices.Compare(have[:], want[:]) {
	case -1:
		return "available"
	case 1:
		return "ahead"
	default:
		return "current"
	}
}

// Run returns 0 for a completed check, no-op or install, 1 for an update
// failure, and 2 for incorrect arguments. No updater runs during a build.
func Run(ctx context.Context, args []string, current, revision string) int {
	modified := false
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.modified" && setting.Value == "true" {
				modified = true
			}
		}
	}
	return command(ctx, args, current, revision, modified, executable, os.Stdout, os.Stderr)
}

func command(ctx context.Context, args []string, current, revision string, modified bool, locate func() (target, error), out, diag io.Writer) int {
	o, err := parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, help)
		return 0
	}
	r := result{Current: current, Revision: revision, Source: "github"}
	if o.dir != "" {
		r.Source = "local"
	}
	code := 2
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err = r.update(ctx, o, modified, locate)
		code = 1
	}
	if err != nil {
		r.Status = "error"
		r.Error = err.Error()
	} else {
		code = 0
	}
	if o.json {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return 1
		}
	} else if err != nil {
		fmt.Fprintln(diag, "gust update:", err)
	} else {
		fmt.Fprintln(out, r.message())
	}
	return code
}

func (r result) message() string {
	installed := r.Current
	if _, stable := version("v" + installed); stable {
		installed = "v" + installed
	}
	switch r.Status {
	case "updated":
		return fmt.Sprintf("Updated Gust from %s to %s.", installed, r.Target)
	case "current":
		return fmt.Sprintf("Gust %s is already installed.", r.Target)
	case "development":
		return fmt.Sprintf("Development build %s (%s). To install %s, run gust update --version %s.", installed, r.Revision, r.Target, r.Target)
	case "ahead":
		return fmt.Sprintf("Installed Gust %s is newer than %s.", installed, r.Target)
	default:
		return fmt.Sprintf("Gust %s is available. You have %s.", r.Target, installed)
	}
}

func (r *result) update(ctx context.Context, o options, modified bool, locate func() (target, error)) error {
	rel, err := resolve(ctx, o)
	if err != nil {
		return err
	}
	r.Target, r.Asset = rel.tag, rel.binary.Name
	r.Status = decision(r.Current, r.Target, modified)
	// A local check can verify all bytes with no downloads. A network
	// check inspects release metadata alone and never executes an asset.
	var data []byte
	if o.dir != "" {
		data, err = rel.verified(ctx)
		if err != nil {
			return err
		}
	}
	if o.check || r.Status == "current" || (r.Status == "ahead" && o.tag == "") {
		return nil
	}
	if r.Status == "development" && o.tag == "" {
		return fmt.Errorf("keeping the development build. To replace it, run gust update --version %s", r.Target)
	}
	dst, err := locate()
	if err != nil {
		return err
	}
	if data == nil {
		data, err = rel.verified(ctx)
		if err != nil {
			return err
		}
	}
	if err := dst.replace(ctx, data); err != nil {
		return err
	}
	r.Status, r.Changed = "updated", true
	return nil
}
