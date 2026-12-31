package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gust/internal/store"
	"gust/internal/worker"
	"gust/internal/zig"
)

const maxAffinityEntries = 512

// A slot has at most one active compiler. Connections are lazy, so a warm
// build does not require a running Sortie host or network connectivity.
type slot struct {
	index  int
	name   string
	conn   *transport
	failed error
}

type Pool struct {
	ctx       context.Context
	config    Config
	hello     worker.Hello
	s         *store.Store
	binary    func() (binary, error)
	all       []*slot
	mu        sync.Mutex
	idle      []*slot
	wake      chan struct{}
	affinity  map[string]string
	affPath   string
	remaining atomic.Int64
	exhausted chan struct{}
	last      *slot // published by closing exhausted
}

func New(ctx context.Context, c Config, s *store.Store, t zig.Tool, id string) *Pool {
	p := &Pool{
		ctx:       ctx,
		config:    c,
		s:         s,
		hello:     worker.Hello{Protocol: worker.Protocol, Version: t.Version, ToolID: id},
		binary:    sync.OnceValues(loadBinary),
		wake:      make(chan struct{}, 1),
		affinity:  make(map[string]string),
		exhausted: make(chan struct{}),
	}
	if s != nil && s.Dir != "" {
		p.affPath = filepath.Join(s.Dir, "affinity.json")
		p.loadAffinity()
	}
	p.remaining.Store(int64(len(c.Workers)))
	for i, name := range c.Workers {
		w := &slot{index: i, name: name}
		p.all = append(p.all, w)
		p.idle = append(p.idle, w)
	}
	return p
}

func (p *Pool) loadAffinity() {
	data, err := os.ReadFile(p.affPath)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(data, &m) == nil {
		p.affinity = m
	}
}

func planAffinityKey(plan zig.Plan) string {
	var cmd, target, opt string
	if len(plan.Args) > 0 {
		cmd = plan.Args[0]
	}
	for i := 1; i < len(plan.Args); i++ {
		arg := plan.Args[i]
		switch arg {
		case "-target":
			if i+1 < len(plan.Args) {
				target = plan.Args[i+1]
				i++
			}
		case "-O":
			if i+1 < len(plan.Args) {
				opt = strings.ToLower(plan.Args[i+1])
				i++
			}
		default:
			if v, ok := strings.CutPrefix(arg, "-O"); ok && v != "" {
				opt = strings.ToLower(v)
			}
		}
	}
	return cmd + "\x00" + plan.Name + "\x00" + target + "\x00" + opt
}

func (p *Pool) recordAffinity(plan zig.Plan, workerName string) {
	if p.affPath == "" || workerName == "" {
		return
	}
	key := planAffinityKey(plan)
	p.mu.Lock()
	if p.affinity[key] == workerName {
		p.mu.Unlock()
		return
	}
	if len(p.affinity) >= maxAffinityEntries {
		clear(p.affinity)
	}
	p.affinity[key] = workerName
	payload, err := json.Marshal(p.affinity)
	p.mu.Unlock()
	if err != nil {
		return
	}
	_ = store.Atomic(p.affPath, 0600, func(w io.Writer) error {
		_, err := w.Write(payload)
		return err
	})
}

func (p *Pool) Close() {
	var wg sync.WaitGroup
	for _, w := range p.all {
		if w.conn != nil {
			wg.Go(w.conn.close)
		}
	}
	wg.Wait()
}

func (p *Pool) connect(w *slot) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	if w.failed != nil {
		return w.failed
	}
	if w.conn != nil {
		return nil
	}
	bin, err := p.binary()
	if err == nil {
		cacheDir := ""
		if p.s != nil {
			cacheDir = p.s.Dir
		}
		w.conn, err = p.config.connect(p.ctx, w.name, bin, p.hello, cacheDir)
	}
	if err != nil {
		w.failed = err
	}
	return err
}

func (p *Pool) acquire(plan zig.Plan) (*slot, string, error) {
	key := planAffinityKey(plan)
	for {
		if err := p.ctx.Err(); err != nil {
			return nil, "", err
		}
		p.mu.Lock()
		if len(p.idle) > 0 {
			pick := 0
			if pref := p.affinity[key]; pref != "" {
				for i, w := range p.idle {
					if w.name == pref {
						pick = i
						break
					}
				}
			}
			w := p.idle[pick]
			p.idle = slices.Delete(p.idle, pick, pick+1)
			p.mu.Unlock()
			return w, "", nil
		}
		p.mu.Unlock()

		select {
		case <-p.ctx.Done():
			return nil, "", p.ctx.Err()
		case <-p.exhausted:
			return nil, p.last.name, p.last.failed
		case <-p.wake:
		}
	}
}

// Retire a broken connection for the rest of this build. Only the owner of
// a slot releases it. When the last one fails, wake every pending compiler
// so the coordinator can retry locally instead of waiting for a free slot.
func (p *Pool) release(w *slot) {
	if w.failed == nil {
		p.mu.Lock()
		// Reinsert in config order so cold builds preserve deterministic slot order.
		pos := len(p.idle)
		for i, cur := range p.idle {
			if cur.index > w.index {
				pos = i
				break
			}
		}
		p.idle = slices.Insert(p.idle, pos, w)
		p.mu.Unlock()
		select {
		case p.wake <- struct{}{}:
		default:
		}
	} else if p.remaining.Add(-1) == 0 {
		p.last = w
		close(p.exhausted)
	}
}

// Check returns results in configuration order regardless of boot latency.
func (p *Pool) Check() []error {
	result := make([]error, len(p.all))
	var wg sync.WaitGroup
	for i, w := range p.all {
		wg.Go(func() { result[i] = p.connect(w) })
	}
	wg.Wait()
	return result
}

func (p *Pool) Compile(plan zig.Plan) (worker.Outcome, string, error) {
	var zero worker.Outcome
	if len(p.all) == 0 {
		return zero, "", errors.New("no workers configured")
	}
	w, failedName, err := p.acquire(plan)
	if err != nil {
		return zero, failedName, err
	}
	defer p.release(w)
	if err := p.connect(w); err != nil {
		return zero, w.name, err
	}
	timer := time.AfterFunc(20*time.Minute, w.conn.cancel)
	out, err := w.conn.conn.Submit(p.s, plan)
	timer.Stop()
	if errors.Is(err, worker.ErrAction) {
		return zero, w.name, err
	}
	if err != nil {
		w.conn.cancel()
		w.conn.close()
		w.failed = fmt.Errorf("connection retired: %w", w.conn.detail(err))
		return zero, w.name, w.failed
	}
	p.recordAffinity(plan, w.name)
	return out, w.name, nil
}
