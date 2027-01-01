package fleet

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"gust/internal/relay"
	"gust/internal/resultindex"
)

// An empty command can never start a provider. Older relays reject it and
// the caller continues with the ordinary build. No persistent lease is used.
const directoryStream = "!result-locations-v1"

type resultLocation = resultindex.Location

type resultPages struct {
	First  map[string][]resultLocation
	pool   *Pool
	mu     sync.Mutex
	scan   *resultindex.Scan
	remote *directoryConn
}

func (p *resultPages) More(ctx context.Context, key string) ([]resultLocation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.First[key]) != resultindex.PageSize {
		return nil, nil
	}
	if p.scan != nil {
		p.pool.directoryRequests.Add(1)
		return p.scan.More(ctx, key)
	}
	if p.remote == nil {
		return nil, nil
	}
	p.pool.directoryRequests.Add(1)
	return p.remote.more(ctx, key)
}

func (p *resultPages) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.scan != nil {
		p.scan.Close()
		p.scan = nil
	}
	if p.remote != nil {
		p.remote.Close()
		p.remote = nil
	}
}

type directoryRequest struct {
	Scope   string
	Keys    []string `json:",omitempty"`
	Key     string   `json:",omitempty"`
	Name    string   `json:",omitempty"`
	Version string   `json:",omitempty"`
}

func (p *Pool) lookupResults(ctx context.Context, keys []string) (*resultPages, error) {
	if len(keys) == 0 || len(keys) > resultindex.MaxKeys {
		return nil, errDirectory
	}
	p.directoryRequests.Add(1)
	r := directoryRequest{Scope: p.config.keepRoute(), Keys: keys}
	if p.config.Via == "" {
		d, err := resultindex.Open(r.Scope)
		if err != nil {
			return nil, err
		}
		s, first, err := d.Begin(ctx, keys)
		if err != nil {
			return nil, err
		}
		return &resultPages{pool: p, First: first, scan: s}, nil
	}
	c, err := p.openDirectory(ctx, r)
	if err != nil {
		return nil, err
	}
	var first map[string][]resultLocation
	if err := c.receive(ctx, &first); err != nil {
		c.Close()
		return nil, err
	}
	keep := false
	for _, key := range keys {
		page, ok := first[key]
		if !ok || !validPage(page) {
			c.Close()
			return nil, errDirectory
		}
		keep = keep || len(page) == resultindex.PageSize
	}
	pages := &resultPages{pool: p, First: first}
	if keep {
		pages.remote = c
	} else {
		c.Close()
	}
	return pages, nil
}

func validPage(page []resultLocation) bool {
	if len(page) > resultindex.PageSize {
		return false
	}
	for _, loc := range page {
		if !loc.Valid() {
			return false
		}
	}
	return true
}

func (p *Pool) recordResult(ctx context.Context, key, name string) error {
	return p.changeLocation(ctx, key, resultLocation{Name: name})
}

func (p *Pool) forgetResult(ctx context.Context, key string, loc resultLocation) error {
	if !loc.Valid() {
		return errDirectory
	}
	return p.changeLocation(ctx, key, loc)
}

func (p *Pool) changeLocation(ctx context.Context, key string, loc resultLocation) error {
	p.directoryRequests.Add(1)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r := directoryRequest{Scope: p.config.keepRoute(), Key: key, Name: loc.Name, Version: loc.Version}
	if p.config.Via == "" {
		return r.update(ctx)
	}
	c, err := p.openDirectory(ctx, r)
	if err != nil {
		return err
	}
	defer c.Close()
	var ok bool
	if err := c.receive(ctx, &ok); err != nil {
		return err
	}
	if !ok {
		return errDirectory
	}
	return nil
}

func (r directoryRequest) update(ctx context.Context) error {
	d, err := resultindex.Open(r.Scope)
	if err != nil {
		return err
	}
	if r.Version == "" {
		return d.Record(ctx, r.Key, r.Name)
	}
	return d.Forget(ctx, r.Key, resultLocation{Name: r.Name, Version: r.Version})
}

var errDirectory = errors.New("invalid worker result directory message")

type directoryConn struct {
	*relay.Stream
	pool *Pool
	in   *bufio.Reader
}

func (c *directoryConn) Read(b []byte) (int, error) {
	n, err := c.Stream.Read(b)
	c.pool.directoryReceived.Add(int64(n))
	return n, err
}

func (c *directoryConn) Write(b []byte) (int, error) {
	n, err := c.Stream.Write(b)
	c.pool.directorySent.Add(int64(n))
	return n, err
}

// Send the entire bounded initial request while opening the stream.
func (p *Pool) openDirectory(ctx context.Context, r directoryRequest) (*directoryConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	bin, err := p.binary()
	if err != nil {
		return nil, err
	}
	client, err := p.relay(ctx, bin)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errDirectory
	}
	msg, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	stream, _, err := client.OpenWithHello(ctx, relay.Request{Name: directoryStream, Fresh: true}, append(msg, '\n'))
	if err != nil {
		return nil, err
	}
	p.directorySent.Add(int64(len(msg) + 1))
	c := &directoryConn{Stream: stream, pool: p}
	c.in = bufio.NewReader(c)
	return c, nil
}

func (c *directoryConn) receive(ctx context.Context, dst any) error {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	// Up to 256 keys, 16 bounded names and publication tokens per key.
	return readLine(c.in, 2<<20, dst)
}

func (c *directoryConn) more(ctx context.Context, key string) ([]resultLocation, error) {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := json.NewEncoder(c).Encode(key); err != nil {
		return nil, err
	}
	var page []resultLocation
	if err := readLine(c.in, 16<<10, &page); err != nil {
		return nil, err
	}
	if !validPage(page) {
		return nil, errDirectory
	}
	return page, nil
}

func readLine(r *bufio.Reader, limit int, dst any) error {
	var buf []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(part) > limit-len(buf) {
			return errDirectory
		}
		buf = append(buf, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(buf, dst)
	}
}

// A query owns its cursors until the client closes this stream. No worker
// processes, source files or compiler slots are involved.
func serveDirectory(ctx context.Context, in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	enc := json.NewEncoder(out)
	var req directoryRequest
	if err := readLine(reader, 32<<10, &req); err != nil {
		return err
	}
	if len(req.Keys) == 0 {
		if err := req.update(ctx); err != nil {
			return err
		}
		return enc.Encode(true)
	}
	if req.Key != "" || req.Name != "" || req.Version != "" {
		return errDirectory
	}
	d, err := resultindex.Open(req.Scope)
	if err != nil {
		return err
	}
	scan, first, err := d.Begin(ctx, req.Keys)
	if err != nil {
		return err
	}
	defer scan.Close()
	if err := enc.Encode(first); err != nil {
		return err
	}
	for {
		var key string
		err = readLine(reader, 128, &key)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, ok := first[key]; !ok {
			return errDirectory
		}
		locations, err := scan.More(ctx, key)
		if err != nil {
			return err
		}
		if err := enc.Encode(locations); err != nil {
			return err
		}
	}
}
