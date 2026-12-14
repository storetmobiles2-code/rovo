package pricing

import (
	"context"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

const quoteSweepBatch = 5000

type quoteSweepWorker struct {
	queue.WorkerDefaults[QuoteSweepArgs]
	s *service
}

func (w *quoteSweepWorker) Work(ctx context.Context, _ *queue.Job[QuoteSweepArgs]) error {
	n, err := w.s.SweepQuotes(ctx, quoteSweepBatch)
	if err != nil {
		return err
	}
	if n > 0 {
		w.s.deps.Logger.InfoContext(ctx, "pricing.quotes.swept", "count", n)
	}
	return nil
}

func (s *service) registerJobs(reg *queue.Registry, _ *app.Deps) {
	queue.AddWorker(reg, &quoteSweepWorker{s: s})
	reg.AddPeriodic(time.Hour, QuoteSweepArgs{}, queue.InsertOpts{
		Queue: queue.QueueDefault, UniqueByArgs: true, UniquePeriod: time.Hour,
	})
}
