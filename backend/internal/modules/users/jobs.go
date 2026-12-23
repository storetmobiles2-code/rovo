// SPDX-License-Identifier: Apache-2.0

package users

import (
	"context"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

const uploadSweepBatch = 200

// UploadSweepArgs removes uploads that were started but never completed.
type UploadSweepArgs struct{}

// Kind implements queue.JobArgs.
func (UploadSweepArgs) Kind() string { return "users.upload_sweep" }

type uploadSweepWorker struct {
	queue.WorkerDefaults[UploadSweepArgs]
	deps *app.Deps
}

func (w *uploadSweepWorker) Work(ctx context.Context, _ *queue.Job[UploadSweepArgs]) error {
	n, err := files.New(w.deps).SweepAbandoned(ctx, uploadSweepBatch)
	if n > 0 {
		w.deps.Logger.InfoContext(ctx, "users.uploads.swept", "count", n)
	}
	return err
}

func (s *service) registerJobs(reg *queue.Registry, deps *app.Deps) {
	queue.AddWorker(reg, &uploadSweepWorker{deps: deps})
	reg.AddPeriodic(time.Hour, UploadSweepArgs{}, queue.InsertOpts{
		Queue: queue.QueueDefault, UniqueByArgs: true, UniquePeriod: time.Hour,
	})
}
