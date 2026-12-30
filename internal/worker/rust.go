package worker

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"gust/internal/rustcompile"
	"gust/internal/store"
)

func (c *Conn) serveRust(ctx context.Context, s *store.Store, h Hello) error {
	if h.Version != rustcompile.Version {
		return c.send(Ready{Error: "unsupported Rust version"})
	}
	t, err := rustcompile.Inspect(ctx, filepath.Join(s.Dir, "tools", "rust-"+h.Version, "bin", "rustc"))
	if err != nil || t.ID != h.ToolID {
		return c.send(Ready{Error: "missing or different worker Rust toolchain"})
	}
	if _, err := os.Stat("/usr/bin/bwrap"); err != nil {
		return c.send(Ready{Error: "worker Rust isolation requires Bubblewrap"})
	}
	if err := c.send(Ready{ToolID: t.ID, CPUs: compileSlots()}); err != nil {
		return err
	}
	for {
		var a rustcompile.Action
		if err := c.recv(&a); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := c.processRust(ctx, s, t, a); err != nil {
			return err
		}
	}
}

func (c *Conn) processRust(ctx context.Context, s *store.Store, t rustcompile.Tool, a rustcompile.Action) error {
	if _, err := a.Validate(); err != nil || a.ToolID != t.ID {
		return c.send(answer{Error: "invalid Rust compile request"})
	}
	key := a.Key()
	result, hit := s.Lookup(key)
	if hit {
		_, err := a.CheckResult(result)
		hit = err == nil
		for _, f := range result.Files {
			if !validBlob(s, f) {
				hit = false
				break
			}
		}
	}
	if !hit {
		if err := c.receiveInputs(ctx, s, a.Files); err != nil {
			return err
		}
		var err error
		result, err = withCompileSlot(ctx, s, func() (store.Result, error) {
			return a.Compile(ctx, t, s)
		})
		if err != nil {
			return c.send(answer{Error: err.Error()})
		}
		if err := s.Save(key, result); err != nil {
			return c.send(answer{Error: err.Error()})
		}
	}
	return c.sendResult(s, result, hit)
}
