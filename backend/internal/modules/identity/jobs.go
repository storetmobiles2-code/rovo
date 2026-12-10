package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// AdminInactivityArgs disables staff accounts with no sign-in for adminInactiveAfter (12 §3.4).
type AdminInactivityArgs struct{}

// Kind implements queue.JobArgs.
func (AdminInactivityArgs) Kind() string { return "identity.admin_inactivity" }

type adminInactivityWorker struct {
	queue.WorkerDefaults[AdminInactivityArgs]
	s *service
}

func (w *adminInactivityWorker) Work(ctx context.Context, _ *queue.Job[AdminInactivityArgs]) error {
	ids, err := w.s.DisableInactiveAdmins(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		w.s.deps.Logger.WarnContext(ctx, "security.admin.disabled_for_inactivity", "user_id", id)
	}
	return nil
}

func (s *service) registerJobs(reg *queue.Registry, deps *app.Deps) {
	s.registerOTPJobs(reg, deps)
	queue.AddWorker(reg, &adminInactivityWorker{s: s})
	reg.AddPeriodic(24*time.Hour, AdminInactivityArgs{}, queue.InsertOpts{
		Queue: queue.QueueDefault, UniqueByArgs: true, UniquePeriod: 24 * time.Hour,
	})
}

// DisableInactiveAdmins blocks STAFF accounts whose last sign-in (or creation, if they never
// signed in) is older than adminInactiveAfter, ends their sessions and returns their ids.
func (s *service) DisableInactiveAdmins(ctx context.Context) ([]uuid.UUID, error) {
	now := s.deps.Clock.Now()
	cutoff := now.Add(-adminInactiveAfter)
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) ([]uuid.UUID, error) {
		rows, err := tx.Query(ctx, `UPDATE users SET status = 'BLOCKED', status_reason = 'INACTIVITY'
			WHERE kind = 'STAFF' AND status = 'ACTIVE' AND COALESCE(last_active_at, created_at) < $1
			RETURNING id`, cutoff)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = $2, revoke_reason = 'INACTIVITY'
				WHERE user_id = $1 AND revoked_at IS NULL`, id, now); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO audit_logs (id, occurred_at, actor_type, action, resource_type, resource_id,
				outcome, reason, retention_class) VALUES ($1, $2, 'SYSTEM', 'admin.disabled', 'admin_user', $3, 'SUCCESS',
				'INACTIVITY', 'SECURITY_1Y')`, s.deps.IDs.NewID(), now, id); err != nil {
				return nil, err
			}
		}
		return ids, nil
	})
}
