//go:build integration

package users_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
)

type sweepEnv struct {
	*apptest.Env
	clk   *clock.Fake
	files *files.Service
	owner uuid.UUID
}

func newSweepEnv(t *testing.T) *sweepEnv {
	e := apptest.New(t)
	e.Seed()
	clk := clock.NewFake(time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC))
	e.App.Deps.Clock = clk
	var owner uuid.UUID
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT id FROM users ORDER BY created_at, id LIMIT 1`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	return &sweepEnv{Env: e, clk: clk, files: files.New(e.App.Deps), owner: owner}
}

// upload starts an upload and stores bytes for it, as a browser that then disappears would.
func (e *sweepEnv) upload(t *testing.T, purpose files.Purpose) (id uuid.UUID, bucket, key string) {
	t.Helper()
	ctx := context.Background()
	up, err := e.files.Init(ctx, e.owner, files.InitInput{Purpose: purpose, ContentType: files.TypeJPEG, SizeBytes: 4})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.DB.Pool.QueryRow(ctx, `SELECT bucket, object_key FROM file_objects WHERE id = $1`, up.FileID).Scan(&bucket, &key); err != nil {
		t.Fatal(err)
	}
	e.store(t, bucket, key)
	return up.FileID, bucket, key
}

func (e *sweepEnv) store(t *testing.T, bucket, key string) {
	t.Helper()
	if err := e.App.Deps.Blob.Put(context.Background(), bucket, key, files.TypeJPEG, bytes.NewReader([]byte("data")), 4); err != nil {
		t.Fatal(err)
	}
}

func (e *sweepEnv) exists(bucket, key string) bool {
	rc, err := e.App.Deps.Blob.Get(context.Background(), bucket, key)
	if err == nil {
		_ = rc.Close()
	}
	return err == nil
}

func (e *sweepEnv) status(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var st string
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT status FROM file_objects WHERE id = $1`, id).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestSweepAbandonedUploads(t *testing.T) {
	e := newSweepEnv(t)
	ctx := context.Background()

	image, imageBucket, imageKey := e.upload(t, files.PurposeMenuImage)
	kyc, kycBucket, kycKey := e.upload(t, files.PurposeKYCDoc)
	// A completion that crashed after writing the re-encoded copy leaves it at the final key.
	kycFinal := "kyc/2027/01/" + kyc.String() + ".jpg"
	e.store(t, kycBucket, kycFinal)
	done, doneBucket, doneKey := e.upload(t, files.PurposeMenuImage)
	if _, err := e.DB.Pool.Exec(ctx, `UPDATE file_objects SET status = 'READY' WHERE id = $1`, done); err != nil {
		t.Fatal(err)
	}

	// Nothing is old enough yet.
	e.clk.Set(e.clk.Now().Add(90 * time.Minute))
	if n, err := e.files.SweepAbandoned(ctx, 100); err != nil || n != 0 {
		t.Fatalf("early sweep = %d, %v; want 0", n, err)
	}
	e.clk.Set(e.clk.Now().Add(time.Hour))
	fresh, freshBucket, freshKey := e.upload(t, files.PurposeMenuImage)

	if n, err := e.files.SweepAbandoned(ctx, 100); err != nil || n != 2 {
		t.Fatalf("sweep = %d, %v; want 2", n, err)
	}
	for _, id := range []uuid.UUID{image, kyc} {
		if st := e.status(t, id); st != files.StatusDeleted {
			t.Errorf("abandoned upload status = %s, want DELETED", st)
		}
	}
	for _, o := range [][2]string{{imageBucket, imageKey}, {kycBucket, kycKey}, {kycBucket, kycFinal}} {
		if e.exists(o[0], o[1]) {
			t.Errorf("%s/%s was not deleted", o[0], o[1])
		}
	}
	if e.status(t, done) != files.StatusReady || !e.exists(doneBucket, doneKey) {
		t.Error("a completed upload was swept")
	}
	if e.status(t, fresh) != files.StatusPending || !e.exists(freshBucket, freshKey) {
		t.Error("a fresh upload was swept")
	}
	if n, err := e.files.SweepAbandoned(ctx, 100); err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v; want 0", n, err)
	}
}

// brokenStore refuses to delete one key.
type brokenStore struct {
	blob.Store
	key string
}

func (b brokenStore) Delete(ctx context.Context, bucket, key string) error {
	if key == b.key {
		return errors.New("store unavailable")
	}
	return b.Store.Delete(ctx, bucket, key)
}

func TestSweepKeepsRowsItCouldNotDelete(t *testing.T) {
	e := newSweepEnv(t)
	stuck, _, stuckKey := e.upload(t, files.PurposeMenuImage)
	other, _, _ := e.upload(t, files.PurposeMenuImage)
	e.clk.Set(e.clk.Now().Add(3 * time.Hour))

	working := e.App.Deps.Blob
	e.App.Deps.Blob = brokenStore{Store: working, key: stuckKey}
	n, err := files.New(e.App.Deps).SweepAbandoned(context.Background(), 100)
	if err == nil || n != 1 {
		t.Fatalf("sweep = %d, %v; want 1 and an error", n, err)
	}
	if e.status(t, stuck) != files.StatusPending || e.status(t, other) != files.StatusDeleted {
		t.Fatal("only the upload whose object went away should be marked deleted")
	}

	e.App.Deps.Blob = working
	if n, err := files.New(e.App.Deps).SweepAbandoned(context.Background(), 100); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want 1", n, err)
	}
}
