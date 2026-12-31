package worker

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	switch h.Compiler {
	case "gcc":
		return c.serveCPP(ctx, s, h)
	case "rustc":
		return c.serveRust(ctx, s, h)
	case "":
	default:
		return c.send(Ready{Error: "unknown worker compiler"})
	}
	t, err := resolveTool(ctx, s, h)
	if err != nil {
		return c.send(Ready{Error: err.Error()})
	}
	if err := c.send(Ready{ToolID: h.ToolID, CPUs: compileSlots()}); err != nil {
		return err
	}
	c.enableDict = true
	for {
		var a zig.Action
		if err := c.recv(&a); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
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
		ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		defer cancel()
		if err := c.receiveInputs(ctx, s, a.Files); err != nil {
			return err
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
		result, err = withCompileSlot(ctx, s, func() (store.Result, error) {
			return a.Compile(ctx, t, dir, filepath.Join(work, "cache"), s)
		})
		if err != nil {
			return c.send(answer{Error: err.Error()})
		}
		if err := s.Save(key, result); err != nil {
			return c.send(answer{Error: err.Error()})
		}
	}
	return c.sendResult(s, answer{Result: result, Hit: hit})
}

func (c *Conn) sendResult(s *store.Store, reply answer) error {
	var replyFile store.File
	if len(reply.Result.Reply) > inlineReplyCap {
		replyHash := store.Sum(reply.Result.Reply)
		replyFile = store.File{Path: "reply" + replyBasisExt, Hash: replyHash, Size: int64(len(reply.Result.Reply))}
		if !validBlob(s, replyFile) {
			if err := s.Put(replyFile, bytes.NewReader(reply.Result.Reply)); err != nil {
				return c.send(answer{Error: err.Error()})
			}
		}
		rawReplyHash, err := hex.DecodeString(replyHash)
		if err != nil {
			return c.send(answer{Error: err.Error()})
		}
		reply.Result.Reply = nil
		reply.ReplyHash = rawReplyHash
		reply.ReplySize = replyFile.Size
	}
	if err := c.send(reply); err != nil {
		return err
	}

	var fetch fetchReq
	if err := c.recv(&fetch); err != nil {
		return err
	}
	if len(fetch.Need) > len(reply.Result.Files) || len(fetch.Bases)%prefixBytes != 0 || len(fetch.Bases) > maxBasisHints*prefixBytes ||
		len(fetch.ReplyBases)%prefixBytes != 0 || len(fetch.ReplyBases) > maxReplyHints*prefixBytes ||
		(fetch.NeedReply && replyFile.Hash == "") {
		return errors.New("invalid client fetch request")
	}
	if !fetch.NeedReply && len(fetch.Need) == 0 {
		return nil
	}
	seenIdx := make(map[int]bool, len(fetch.Need))
	for _, idx := range fetch.Need {
		if idx < 0 || idx >= len(reply.Result.Files) || seenIdx[idx] {
			return errors.New("invalid client fetch index")
		}
		seenIdx[idx] = true
	}

	resolveBases := func(packed []byte) []string {
		var out []string
		seen := make(map[string]bool)
		for off := 0; off+prefixBytes <= len(packed); off += prefixBytes {
			if hash, _, ok := resolvePrefix(s, packed[off:off+prefixBytes]); ok && !seen[hash] {
				seen[hash] = true
				out = append(out, hash)
			}
		}
		return out
	}

	if fetch.NeedReply {
		replyBases := resolveBases(fetch.ReplyBases)
		if err := c.writeOutputBlob(s, s.Blob(replyFile.Hash), replyFile, replyBases); err != nil {
			return err
		}
	}
	if len(fetch.Need) > 0 {
		bases := resolveBases(fetch.Bases)
		for _, idx := range fetch.Need {
			f := reply.Result.Files[idx]
			if err := c.writeOutputBlob(s, s.Blob(f.Hash), f, bases); err != nil {
				return err
			}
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
