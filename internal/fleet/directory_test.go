package fleet

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"gust/internal/relay"
	"gust/internal/resultindex"
	"gust/internal/store"
	"gust/internal/worker"
)

func directoryPool(t *testing.T, ctx context.Context, cfg Config) *Pool {
	t.Helper()
	p := newPool(ctx, cfg, nil, worker.Hello{})
	p.binary = func() (binary, error) { return binary{}, nil }
	t.Cleanup(p.cancel)
	if cfg.Via == "" {
		return p
	}
	c, s := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.Close()
		_ = Relay(ctx, s, s)
	}()
	t.Cleanup(func() {
		c.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("relay did not finish")
		}
	})
	if _, err := c.Write(relay.Hello()); err != nil {
		t.Fatal(err)
	}
	client, err := relay.Connect(c, c)
	if err != nil {
		t.Fatal(err)
	}
	p.gateway.client = client
	return p
}

func TestDirectoryRoutes(t *testing.T) {
	for _, via := range []string{"", "gateway"} {
		t.Run("via-"+via, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cfg := Config{Workers: []string{"gust-a", "gust-b"}, Via: via}
			p := directoryPool(t, ctx, cfg)
			key := store.Sum([]byte("add"))
			other := store.Sum([]byte("mul"))
			const n = 2*resultindex.PageSize + 1
			var wg sync.WaitGroup
			for i := range n {
				wg.Go(func() {
					if err := p.recordResult(ctx, key, fmt.Sprintf("gust-%d", i)); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			cfg.Workers = []string{"gust-b", "gust-a"}
			q := directoryPool(t, ctx, cfg)
			pages, err := q.lookupResults(ctx, []string{key, other})
			if err != nil {
				t.Fatal(err)
			}
			defer pages.Close()
			if len(pages.First[other]) != 0 || len(pages.First[key]) != resultindex.PageSize {
				t.Fatal("unexpected initial pages")
			}
			seen := map[string]resultLocation{}
			for page := pages.First[key]; len(page) > 0; {
				for _, loc := range page {
					if _, dup := seen[loc.Name]; dup {
						t.Fatal("duplicate location")
					}
					seen[loc.Name] = loc
				}
				page, err = pages.More(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
			}
			pages.Close()
			if len(seen) != n {
				t.Fatal(len(seen))
			}
			if p.directoryRequests.Load() != n || q.directoryRequests.Load() != 4 {
				t.Fatal("request accounting")
			}
			for _, pool := range []*Pool{p, q} {
				if (pool.directorySent.Load() > 0) != (via != "") || (pool.directoryReceived.Load() > 0) != (via != "") {
					t.Fatal("wire accounting")
				}
			}
			for name, loc := range seen {
				if name == "gust-0" {
					if err := p.recordResult(ctx, key, name); err != nil {
						t.Fatal(err)
					}
				}
				if err := q.forgetResult(ctx, key, loc); err != nil {
					t.Fatal(err)
				}
			}
			check := func(pool *Pool, count int) {
				t.Helper()
				res, err := pool.lookupResults(ctx, []string{key})
				if err != nil {
					t.Fatal(err)
				}
				defer res.Close()
				got := res.First[key]
				if len(got) != count || count == 1 && (got[0].Name != "gust-0" || got[0] == seen["gust-0"]) {
					t.Fatal(got)
				}
				if next, err := res.More(ctx, key); err != nil || len(next) != 0 {
					t.Fatal(next, err)
				}
			}
			check(p, 1)
			cfg.Sortie = "other-sortie"
			check(directoryPool(t, ctx, cfg), 0)
			if err := q.forgetResult(ctx, key, resultLocation{}); !errors.Is(err, errDirectory) {
				t.Fatal(err)
			}
			if _, err := q.lookupResults(ctx, nil); !errors.Is(err, errDirectory) {
				t.Fatal(err)
			}
			cancel()
			if _, err := q.lookupResults(ctx, []string{key}); err == nil {
				t.Fatal("cancelled lookup succeeded")
			}
		})
	}
}

func TestDirectoryRejectsInvalidRequests(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	h := strings.Repeat("a", 64)
	for _, input := range []string{
		"{}", "null", "{", strings.Repeat(" ", 33<<10) + "{}",
		`{"Scope":"` + h + `","Keys":["` + h + `"],"Key":"` + h + `"}`,
		`{"Scope":"` + h + `","Keys":["` + h + `"]}` + "\n\"outside\"",
	} {
		var out bytes.Buffer
		if err := serveDirectory(t.Context(), strings.NewReader(input+"\n"), &out); err == nil {
			t.Fatal("accepted invalid message")
		}
	}
	var dst string
	if err := readLine(bufio.NewReader(strings.NewReader("\""+h+"\"\n")), len(h)+2, &dst); !errors.Is(err, errDirectory) {
		t.Fatal(err)
	}
	if validPage([]resultLocation{{Name: "x"}}) || validPage(make([]resultLocation, resultindex.PageSize+1)) {
		t.Fatal("accepted invalid reply")
	}
}
