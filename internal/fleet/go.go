package fleet

import (
	"context"

	"gust/internal/gocompile"
	"gust/internal/store"
	"gust/internal/worker"
)

func NewGo(ctx context.Context, c Config, s *store.Store, t *gocompile.Tools, slots *LocalSlots, links *RustLinks) *Pool {
	return newNative(ctx, c, s, t.Bundle.Key(), "go", gocompile.Version, t.Bundle, t.Local, slots, links)
}

func (p *Pool) DoGo(t *gocompile.Tools, plan *gocompile.Plan, local func(context.Context) (store.Result, error), retry func(string, error)) (Done, error) {
	return p.do(plan.Action.Files, func(c *worker.Conn) (worker.Outcome, error) {
		return c.SubmitGo(p.s, t, plan)
	}, local, retry)
}
