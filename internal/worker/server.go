package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gust/internal/store"
	"gust/internal/zig"
)

// Serve owns no listening socket. Its parent is the authenticated SSH session.
func Serve(ctx context.Context, s *store.Store, in io.Reader, out io.Writer) error {
	c := NewConn(in, out)
	var h Hello
	if err := c.recv(&h); err != nil {
		return err
	}
	if h.Protocol != Protocol || !store.ValidHash(h.ToolID) {
		return c.send(Ready{Error: "invalid worker handshake"})
	}
	t, err := resolveTool(ctx, s, h)
	if err != nil {
		return c.send(Ready{Error: err.Error()})
	}
	if err := c.send(Ready{ToolID: h.ToolID}); err != nil {
		return err
	}
	for {
		var a zig.Action
		if err := c.recv(&a); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if len(a.Args) == 0 && len(a.Files) == 0 {
			ready := Ready{ToolID: h.ToolID}
			if id, err := t.Fingerprint(s.Dir); err != nil || id != h.ToolID || a.ToolID != h.ToolID || a.Version != h.Version {
				ready = Ready{Error: "the worker toolchain changed"}
			}
			if err := c.send(ready); err != nil {
				return err
			}
			continue
		}
		if err := c.process(ctx, s, h, t, a); err != nil {
			return err
		}
	}
}

func (c *Conn) process(ctx context.Context, s *store.Store, h Hello, t zig.Tool, a zig.Action) error {
	if a.ToolID != h.ToolID || a.Version != h.Version || !zig.IsCompile(a.Args) || store.Validate(a.Files) != nil {
		return c.send(answer{Error: "invalid compile request"})
	}
	key := a.Key()
	result, hit := s.Lookup(key)
	if hit {
		// Lookup verifies the action record and blob sizes. A same-size
		// damaged blob would otherwise poison every retry from every client.
		hit = checkReply(a, result.Reply) == nil
		for _, f := range result.Files {
			if !validBlob(s, f) {
				hit = false
				break
			}
		}
	}
	if !hit {
		seen := make(map[string]bool)
		var needed []store.File
		var request answer
		for _, f := range a.Files {
			if seen[f.Hash] {
				continue
			}
			seen[f.Hash] = true
			if validBlob(s, f) {
				continue
			}
			needed = append(needed, f)
			request.Need = append(request.Need, f.Hash)
		}
		if len(needed) > 0 {
			if err := c.send(request); err != nil {
				return err
			}
			for _, f := range needed {
				if err := c.readFile(s, f); err != nil {
					return err
				}
			}
		}
		work, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "job-*")
		if err != nil {
			return c.send(answer{Error: err.Error()})
		}
		defer os.RemoveAll(work)
		dir := filepath.Join(work, "src")
		if err := s.Stage(a.Files, dir); err != nil {
			return c.send(answer{Error: err.Error()})
		}
		// Validate the portable command on the worker too. Use an independent
		// cache directory, preserving any generated sources staged under src.
		if err := validate(t, a, dir); err != nil {
			return c.send(answer{Error: err.Error()})
		}
		result, err = a.Compile(ctx, t, dir, filepath.Join(work, "cache"), s)
		if err != nil {
			return c.send(answer{Error: err.Error()})
		}
		if err := s.Save(key, result); err != nil {
			return c.send(answer{Error: err.Error()})
		}
	}
	if err := c.send(answer{Result: result, Hit: hit}); err != nil {
		return err
	}
	for _, f := range result.Files {
		if err := c.writeFile(s.Blob(f.Hash), f); err != nil {
			return err
		}
	}
	return c.out.Flush()
}

func validBlob(s *store.Store, f store.File) bool {
	if !s.Has(f) {
		return false
	}
	got, err := store.Describe(s.Blob(f.Hash), f.Path)
	return err == nil && got.Hash == f.Hash && got.Size == f.Size
}

func validate(t zig.Tool, a zig.Action, dir string) error {
	// Worker arguments are already normalized. Replanning must be idempotent.
	args := append(append([]string(nil), a.Args...), "--listen=-")
	p, err := zig.PlanCompile(t, a.ToolID, dir, args, true)
	if err != nil {
		return fmt.Errorf("validate worker request: %w", err)
	}
	if p.Key() != a.Key() {
		return errors.New("worker plan differs from client plan")
	}
	for _, arg := range a.Args {
		if strings.IndexByte(arg, 0) >= 0 {
			return errors.New("invalid worker argument")
		}
	}
	return nil
}
