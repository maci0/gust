package app

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"gust/internal/store"
)

const cacheHelp = `USAGE
  gust cache [stats | verify | clear] [--json]
  gust cache prune --max-size SIZE [--json]

COMMANDS
  stats     Show the location and size of the local cache
  verify    Check every entry and remove damaged ones
  prune     Remove the least recently used results above a size
  clear     Remove all cached results

OPTIONS
  --max-size SIZE  Bytes, or a number followed by K, M, G or T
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
func cacheCommand(args []string, out, diag io.Writer) int {
	action := "stats"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("gust cache", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "")
	limit := int64(-1)
	flags.Func("max-size", "", func(text string) (err error) { limit, err = parseSize(text); return err })
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) || action == "help" {
		fmt.Fprint(out, cacheHelp)
		return 0
	}
	switch {
	case err != nil:
	case flags.NArg() != 0:
		err = fmt.Errorf("unexpected argument %q", flags.Arg(0))
	case action != "stats" && action != "verify" && action != "prune" && action != "clear":
		err = fmt.Errorf("unknown cache command %q", action)
	case (action == "prune") != (limit >= 0):
		err = errors.New("prune needs --max-size, and no other cache command accepts it")
	}
	if err != nil {
		fmt.Fprintf(diag, "gust: %v (see gust cache --help)\n", err)
		return 2
	}
	r, err := maintain(action, limit)
	if err != nil {
		fmt.Fprintln(diag, "gust:", err)
		return 1
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return 1
		}
	} else {
		fmt.Fprintf(out, "Location  %s\nResults   %d\nFiles     %d\nSize      %s\n", r.Path, r.Actions, r.Blobs, formatSize(r.Bytes))
		if r.Damaged != nil {
			fmt.Fprintf(out, "Damaged   %d removed\n", *r.Damaged)
		}
		if r.Removed != nil {
			fmt.Fprintf(out, "Freed     %s\n", formatSize(*r.Removed))
		}
	}
	if r.Damaged != nil && *r.Damaged > 0 {
		return 1
	}
	return 0
}

func maintain(action string, limit int64) (cacheReport, error) {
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
	before, err := s.Usage()
	if err != nil {
		return r, err
	}
	switch action {
	case "verify":
		n, err := s.Verify()
		r.Damaged = &n
		if err != nil {
			return r, err
		}
	case "prune":
		err = s.Prune(limit, time.Now())
	case "clear":
		err = s.Clear()
	}
	if err != nil {
		return r, err
	}
	r.Usage, err = s.Usage()
	if action == "prune" || action == "clear" {
		freed := max(0, before.Bytes-r.Bytes)
		r.Removed = &freed
	}
	return r, err
}
