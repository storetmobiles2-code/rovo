package support

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: tickets never hold up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser deletes the person's messages and takes their name off their tickets. The tickets
// stay for the money decisions recorded on them.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	if err := res.Exec(ctx, tx, "ticket_messages", `DELETE FROM ticket_messages WHERE author_user_id = $1
		AND author_type = 'REQUESTER'`, sub.UserID); err != nil {
		return res, err
	}
	err := res.Exec(ctx, tx, "support_tickets.requester", `UPDATE support_tickets SET requester_user_id = NULL,
		subject = 'Account deleted' WHERE requester_user_id = $1`, sub.UserID)
	return res, err
}
