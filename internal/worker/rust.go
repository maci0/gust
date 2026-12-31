package worker

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"gust/internal/rustcompile"
	"gust/internal/store"
)

func (c *Conn) serveRust(ctx context.Context, s *store.Store, h Hello) error {
	if h.Version != rustcompile.Version {
		return c.send(Ready{Error: "unsupported Rust version"})
	}
	if _, err := os.Stat("/usr/bin/bwrap"); err != nil {
		return c.send(Ready{Error: "worker Rust isolation requires Bubblewrap"})
	}
	if err := c.send(Ready{ToolID: h.ToolID, CPUs: compileSlots()}); err != nil {
		return err
	}
	c.enableDict = true
	var bundle rustcompile.Bundle
	if err := c.recv(&bundle); err != nil {
		return err
	}
	if err := bundle.Check(); err != nil || bundle.Key() != h.ToolID {
		return c.send(answer{Error: "invalid Rust toolchain manifest"})
	}
	staged, err := c.stageRustToolchain(ctx, s, bundle, h.ToolID)
	if err != nil {
		return c.send(answer{Error: err.Error()})
	}
	t := rustcompile.Tool{Bundle: bundle, ID: h.ToolID, Root: bundle.Root(), Staged: staged}
	if err := c.send(answer{}); err != nil {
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
	p, err := a.Validate()
	if err != nil || a.CheckTool(t) != nil {
		return c.send(answer{Error: "invalid Rust compile request"})
	}
	key := a.Key()
	result, hit := s.Lookup(key)
	var reply answer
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
		queued := time.Now()
		result, err = withCompileSlots(ctx, s, p.WorkerSlots(), func() (store.Result, error) {
			start := time.Now()
			reply.Queue = start.Sub(queued)
			result, err := a.Compile(ctx, t, s, &reply.Compile)
			reply.Stage = time.Since(start) - reply.Compile
			return result, err
		})
		if err != nil {
			if errors.Is(err, rustcompile.ErrCPU) {
				return c.send(answer{Error: err.Error(), Failure: failureRustCPU})
			}
			return c.send(answer{Error: err.Error()})
		}
		if err := s.Save(key, result); err != nil {
			return c.send(answer{Error: err.Error()})
		}
	}
	reply.Result, reply.Hit = result, hit
	return c.sendResult(s, reply)
}

// Stage each verified runtime once. All connections mount the published tree
// read-only. The per-tool lock also prevents simultaneous first uploads.
func (c *Conn) stageRustToolchain(ctx context.Context, s *store.Store, b rustcompile.Bundle, key string) (string, error) {
	base := filepath.Join(s.Dir, "rust-tools")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	dir := filepath.Join(base, key)
	lock, err := os.OpenFile(dir+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if stamp, err := os.ReadFile(filepath.Join(dir, ".ready")); err == nil && string(stamp) == key {
		for _, f := range b.Files {
			info, err := os.Lstat(filepath.Join(dir, f.Path))
			if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
				return "", errors.New("installed Rust toolchain file changed")
			}
		}
		return dir, nil
	}
	if err := c.receiveInputs(ctx, s, b.Files); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(base, ".tool-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	root := filepath.Join(tmp, "root")
	if err := s.Stage(b.Files, root); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(root, ".ready"), []byte(key), 0400); err != nil {
		return "", err
	}
	if err := os.Rename(root, dir); err != nil {
		return "", err
	}
	return dir, nil
}
