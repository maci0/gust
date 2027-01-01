package fleet

import (
	"context"
	"time"

	"gust/internal/c3compile"
	"gust/internal/store"
	"gust/internal/worker"
)

// C3 has one frontend invocation and one output. Return an empty placement
// for local compilation so only the caller ever writes to the build tree.
func (c Config) C3(ctx context.Context, s *store.Store, dir, exe string, plan c3compile.Plan, retry func(string, error)) Done {
	p := newPool(ctx, c, s, worker.C3Hello())
	defer p.Close()
	p.patience = time.Minute
	done, _ := p.do(plan.Files, func(conn *worker.Conn) (worker.Outcome, error) { return conn.SubmitC3(s, dir, exe, plan) }, func(context.Context) (store.Result, error) { return store.Result{}, nil }, retry)
	return done
}
