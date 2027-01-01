package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"gust/internal/report"
	"gust/internal/store"
)

const cacheHelp = `USAGE
  gust cache [stats | verify] [--json]
  gust cache clear [--dry-run] [--json]
  gust cache prune --max-size SIZE [--dry-run] [--json]

COMMANDS
  stats     Show the location and size of the local cache
  verify    Check every entry and remove damaged ones
  prune     Remove the least recently used results above a size
  clear     Remove all cached results

OPTIONS
  --max-size SIZE  Bytes, or a number followed by K, M, G or T
  --dry-run        Report what would be removed and change nothing
  --json           Print one machine-readable result

EXAMPLES
  gust cache                       Show how much space is used
  gust cache prune --max-size 10G  Keep the most recent 10 GiB
  gust cache verify --json         Check the cache from a script
`

type cacheReport struct {
	Path string `json:"path"`
	store.Usage
	Damaged *int   `json:"damaged,omitempty"`
	Removed *int64 `json:"removed_bytes,omitempty"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

func parseSize(text string) (int64, error) {
	number, shift := text, 0
	if len(text) > 0 {
		if i := strings.IndexByte("KMGT", text[len(text)-1]&^0x20); i >= 0 {
			number, shift = text[:len(text)-1], 10*(i+1)
		}
	}
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n < 0 || n > (1<<62)>>shift {
		return 0, fmt.Errorf("invalid size %q, expected a number such as 500M or 10G", text)
	}
	return n << shift, nil
}

func formatSize(n int64) string {
	value, unit := float64(n), "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if value < 1024 {
			break
		}
		value, unit = value/1024, next
	}
	if unit == "B" {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, unit)
}

// cacheCommand returns 1 when it found damage, so a script can react even
// though the damaged entries are already gone.
func cacheCommand(p parsed, out io.Writer) (int, error) {
	action := strings.TrimPrefix(p.name, "cache ")
	var limit int64
	if text, ok := p.values["--max-size"]; ok {
		var err error
		if limit, err = parseSize(text); err != nil {
			return 0, report.As("usage", "See gust help cache", err)
		}
	}
	r, err := maintain(action, limit, p.has("--dry-run"))
	if err != nil {
		return 0, err
	}
	if p.json {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return 0, err
		}
	} else {
		fmt.Fprintf(out, "Location  %s\nResults   %d\nFiles     %d\nSize      %s\n", r.Path, r.Actions, r.Blobs, formatSize(r.Bytes))
		if r.Damaged != nil {
			fmt.Fprintf(out, "Damaged   %d removed\n", *r.Damaged)
		}
		if r.Removed != nil && r.DryRun {
			fmt.Fprintf(out, "Would free  %s\n", formatSize(*r.Removed))
		} else if r.Removed != nil {
			fmt.Fprintf(out, "Freed     %s\n", formatSize(*r.Removed))
		}
	}
	if r.Damaged != nil && *r.Damaged > 0 {
		return 1, nil
	}
	return 0, nil
}

func maintain(action string, limit int64, dry bool) (cacheReport, error) {
	var r cacheReport
	dir, err := store.UserDir()
	if err != nil {
		return r, err
	}
	r.Path = dir
	// Looking at a cache that was never used must not create one.
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	s, err := store.Open(dir)
	if err != nil {
		return r, err
	}
	r.DryRun = dry
	switch action {
	case "verify":
		n, err := s.Verify()
		r.Damaged = &n
		if err != nil {
			return r, err
		}
	case "prune":
		var freed int64
		r.Usage, freed, err = s.PruneUsage(limit, time.Now(), dry)
		r.Removed = &freed
		return r, err
	case "clear":
		var freed int64
		freed, err = s.Clear(dry)
		r.Removed = &freed
	}
	if err != nil {
		return r, err
	}
	r.Usage, err = s.Usage()
	return r, err
}
