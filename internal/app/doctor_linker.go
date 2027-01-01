package app

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"gust/internal/linker"
)

func (d *diagnosis) linkers(ctx context.Context, setting string, check func(context.Context, string, string) error) {
	if setting == "" || setting == "default" {
		return
	}
	if err := linker.Validate(setting); err != nil {
		d.add("linker", "problem", err.Error(), "Correct or unset GUST_LINKER")
		return
	}
	names := []string{setting}
	failure := "problem"
	if setting == "auto" {
		names = linker.Candidates
		failure = "info"
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for _, name := range names {
		var results []string
		status, fix := failure, "Check the native driver and linker on PATH, or unset GUST_LINKER"
		for _, tool := range []string{"gcc", "clang", "cc"} {
			// Use cc as a fallback on systems without the named drivers.
			if tool == "cc" && len(results) != 0 {
				break
			}
			path, err := exec.LookPath(tool)
			if err != nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				results = append(results, err.Error())
				break
			}
			if err := check(ctx, path, name); err != nil {
				results = append(results, tool+" "+err.Error())
				continue
			}
			results = append(results, tool+" passed")
			status, fix = "ok", ""
		}
		if len(results) == 0 {
			results = append(results, "no GCC, Clang or cc on PATH")
		}
		d.add("linker."+name, status, strings.Join(results, ", "), fix)
	}
}
