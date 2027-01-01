// Command shimcache reuses the local Zig action cache for Gust's own shim.
// Any failure returns control to build.sh for direct compiler diagnostics.
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"gust/internal/store"
	"gust/internal/zig"
)

func main() {
	if err := build(context.Background(), os.Args[1:]); err != nil {
		os.Exit(1)
	}
}

func build(ctx context.Context, args []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	s, err := store.Open(filepath.Join(dir, ".zig-cache", "gust-shim"))
	if err != nil {
		return err
	}
	tool, err := zig.DirectTool(ctx, "zig")
	if err != nil {
		return err
	}
	id, err := tool.Fingerprint(s.Dir)
	if err != nil {
		return err
	}
	p, err := zig.PlanCompile(tool, id, dir, args, false)
	if err != nil {
		return err
	}
	if tool.Version != "0.17.1" || p.Foreign != nil || p.Args[0] != "build-exe" || p.Output == "" {
		return errors.New("unsupported shim build")
	}
	key := p.Key()
	if result, ok := s.Lookup(key); ok {
		if _, err := p.ParseResult(result); err == nil {
			if err := publish(p, s, result); err == nil {
				return nil
			}
		}
	}
	cache, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "zig-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cache)
	result, err := p.Compile(ctx, tool, dir, cache, s)
	if err != nil {
		return err
	}
	if err := publish(p, s, result); err != nil {
		return err
	}
	// A failed cache write should not cause a second compilation.
	_ = s.Save(key, result)
	return nil
}

func publish(p zig.Plan, s *store.Store, result store.Result) error {
	if err := p.VerifySources(p.Dir); err != nil {
		return err
	}
	_, err := p.Publish(s, result.Files)
	return err
}
