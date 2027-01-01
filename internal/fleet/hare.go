package fleet

import (
	"context"

	"gust/internal/harecompile"
	"gust/internal/store"
	"gust/internal/worker"
)

func NewHare(ctx context.Context, c Config, s *store.Store, t *harecompile.Tools, slots *LocalSlots, links *RustLinks) *Pool {
	return newNative(ctx, c, s, t.Key(), "hare", harecompile.Version, t.Bundle, t.Upload, slots, links)
}

func (p *Pool) DoHare(t *harecompile.Tools, plan *harecompile.Plan, local func(context.Context) (store.Result, error), retry func(string, error)) (Done, error) {
	return p.do(plan.Files, func(conn *worker.Conn) (worker.Outcome, error) {
		return conn.SubmitHare(p.s, t, plan)
	}, local, retry)
}
