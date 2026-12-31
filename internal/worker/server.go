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

	"gust/internal/repro"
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
	c.enableDict = true
	for {
		var req wireAction
		if err := c.recv(&req); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		files, err := fromWireFiles(req.Files)
		if err != nil {
			if err := c.send(wireAnswer{Error: "invalid compile request"}); err != nil {
				return err
			}
			continue
		}
		a := zig.Action{
			ToolID:          h.ToolID,
			Version:         h.Version,
			Args:            req.Args,
			Files:           files,
			SourceDateEpoch: req.SourceDateEpoch,
		}
		if err := c.process(ctx, s, h, t, a); err != nil {
			return err
		}
	}
}

func (c *Conn) process(ctx context.Context, s *store.Store, h Hello, t zig.Tool, a zig.Action) error {
	if a.ToolID != h.ToolID || a.Version != h.Version || !zig.IsCompile(a.Args) ||
		store.Validate(a.Files) != nil || repro.ValidateSourceDateEpoch(a.SourceDateEpoch) != nil {
		return c.send(wireAnswer{Error: "invalid compile request"})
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
		var request wireAnswer
		for _, f := range a.Files {
			if seen[f.Hash] {
				continue
			}
			seen[f.Hash] = true
			if validBlob(s, f) {
				continue
			}
			raw, err := hex.DecodeString(f.Hash)
			if err != nil {
				return c.send(wireAnswer{Error: "invalid input hash"})
			}
			needed = append(needed, f)
			request.Need = append(request.Need, raw)
		}
		if len(needed) > 0 {
			if err := c.send(request); err != nil {
				return err
			}
			if err := c.readInputBatch(s, needed); err != nil {
				return err
			}
		}
		work, err := os.MkdirTemp(filepath.Join(s.Dir, "tmp"), "job-*")
		if err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
		defer os.RemoveAll(work)
		dir := filepath.Join(work, "src")
		if err := s.Stage(a.Files, dir); err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
		// Validate the portable command on the worker too. Use an independent
		// cache directory, preserving any generated sources staged under src.
		if err := validate(t, a, dir); err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
		result, err = a.Compile(ctx, t, dir, filepath.Join(work, "cache"), s)
		if err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
		if err := s.Save(key, result); err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
	}
	wf, err := toWireFiles(result.Files)
	if err != nil {
		return c.send(wireAnswer{Error: err.Error()})
	}
	ans := wireAnswer{Files: wf, Hit: hit}
	var replyFile store.File
	if len(result.Reply) <= inlineReplyCap {
		ans.Reply = result.Reply
	} else {
		replyHash := store.Sum(result.Reply)
		replyFile = store.File{Path: "reply" + replyBasisExt, Hash: replyHash, Size: int64(len(result.Reply))}
		if !validBlob(s, replyFile) {
			if err := s.Put(replyFile, bytes.NewReader(result.Reply)); err != nil {
				return c.send(wireAnswer{Error: err.Error()})
			}
		}
		rawReplyHash, err := hex.DecodeString(replyHash)
		if err != nil {
			return c.send(wireAnswer{Error: err.Error()})
		}
		ans.ReplyHash = rawReplyHash
		ans.ReplySize = replyFile.Size
	}
	if err := c.send(ans); err != nil {
		return err
	}

	var fetch fetchReq
	if err := c.recv(&fetch); err != nil {
		return err
	}
	if len(fetch.Need) > len(result.Files) || len(fetch.Bases)%prefixBytes != 0 || len(fetch.Bases) > maxBasisHints*prefixBytes ||
		len(fetch.ReplyBases)%prefixBytes != 0 || len(fetch.ReplyBases) > maxReplyHints*prefixBytes ||
		(fetch.NeedReply && replyFile.Hash == "") {
		return errors.New("invalid client fetch request")
	}
	if !fetch.NeedReply && len(fetch.Need) == 0 {
		return nil
	}
	seenIdx := make(map[int]bool, len(fetch.Need))
	for _, idx := range fetch.Need {
		if idx < 0 || idx >= len(result.Files) || seenIdx[idx] {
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
			f := result.Files[idx]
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
	// Worker arguments are already normalized. Replanning must be idempotent,
	// and SOURCE_DATE_EPOCH must come from the action rather than the worker.
	p, err := zig.PlanWorker(t, a, dir)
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
