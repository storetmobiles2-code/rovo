//go:build integration

package queue_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testutil"
)

type slowArgs struct{}

func (slowArgs) Kind() string { return "test.slow" }

// slowWorker says when it has started, then waits for release and uses the pool.
type slowWorker struct {
	queue.WorkerDefaults[slowArgs]
	db      *testutil.DB
	started chan struct{}
	release chan struct{}
	result  chan error
}

func (w *slowWorker) Work(ctx context.Context, _ *queue.Job[slowArgs]) error {
	close(w.started)
	select {
	case <-w.release:
	case <-ctx.Done():
		w.result <- ctx.Err()
		return ctx.Err()
	}
	_, err := w.db.Pool.Exec(ctx, `SELECT 1`)
	w.result <- err
	return err
}

func startSlowJob(t *testing.T) (*queue.Client, *slowWorker, context.CancelFunc) {
	t.Helper()
	d := testutil.NewDB(t)
	w := &slowWorker{db: d, started: make(chan struct{}), release: make(chan struct{}), result: make(chan error, 1)}
	reg := queue.NewRegistry()
	queue.AddWorker(reg, w)
	c, err := queue.New(d.Pool, reg, queue.Config{Queues: map[string]int{queue.QueueDefault: 2}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Enqueue(ctx, slowArgs{}, queue.InsertOpts{Queue: queue.QueueDefault}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.started:
	case <-time.After(20 * time.Second):
		t.Fatal("the job did not start")
	}
	return c, w, cancel
}

// The shutdown signal cancels the context given to Start. A running job must still finish, with
// the pool open, before Stop returns.
func TestStopWaitsForRunningJobs(t *testing.T) {
	c, w, signal := startSlowJob(t)
	signal()

	stopped := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		stopped <- c.Stop(ctx)
	}()
	select {
	case err := <-stopped:
		t.Fatalf("Stop returned (%v) while a job was running", err)
	case err := <-w.result:
		t.Fatalf("the job was interrupted: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(w.release)
	if err := <-w.result; err != nil {
		t.Fatalf("job: %v", err)
	}
	if err := <-stopped; err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

// A job that outlives the drain time is cancelled, and Stop still waits for it to return.
func TestStopCancelsJobsAtTheDeadline(t *testing.T) {
	c, w, _ := startSlowJob(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := c.Stop(ctx)
	if err == nil || !strings.Contains(err.Error(), "drain deadline") {
		t.Fatalf("Stop = %v, want a drain deadline error", err)
	}
	select {
	case err := <-w.result:
		if err == nil {
			t.Fatal("the job finished instead of being cancelled")
		}
	default:
		t.Fatal("Stop returned before the job did")
	}
}
