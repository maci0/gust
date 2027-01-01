// Package jvmcheck compares native build-cache behavior with and without Gust.
package jvmcheck

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type traffic struct{ stored, loaded int }

// Maven and Gradle each use their own loopback server. Keep the request
// bodies in memory and count only data transferred for successful operations.
type cache struct {
	mu    sync.Mutex
	data  map[string][]byte
	bytes traffic
}

func (c *cache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch r.Method {
	case "PUT":
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		c.data[r.URL.Path] = body
		c.bytes.stored += len(body)
		w.WriteHeader(http.StatusCreated)
	case "GET", "HEAD":
		body, ok := c.data[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method == "GET" {
			n, _ := w.Write(body)
			c.bytes.loaded += n
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (c *cache) take() traffic {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bytes
	c.bytes = traffic{}
	return b
}

func serve(t *testing.T) (string, *cache) {
	c := &cache{data: make(map[string][]byte)}
	server := httptest.NewServer(c)
	t.Cleanup(server.Close)
	return server.URL + "/cache/", c
}

func TestCacheAccounting(t *testing.T) {
	_, c := serve(t)
	for _, tc := range []struct {
		method string
		status int
		bytes  traffic
	}{{"GET", 404, traffic{}}, {"PUT", 201, traffic{stored: 3}}, {"HEAD", 200, traffic{}}, {"GET", 200, traffic{loaded: 3}}, {"DELETE", 405, traffic{}}} {
		w := httptest.NewRecorder()
		c.ServeHTTP(w, httptest.NewRequest(tc.method, "/cache/item", strings.NewReader("abc")))
		if w.Code != tc.status || c.take() != tc.bytes || c.take() != (traffic{}) {
			t.Fatalf("incorrect %s accounting", tc.method)
		}
	}
}
