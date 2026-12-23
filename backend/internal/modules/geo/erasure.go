package geo

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: the waiting list never holds up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser takes the person off the waiting list.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	err := res.Exec(ctx, tx, "waitlist", `DELETE FROM waitlist WHERE user_id = $1 OR phone_e164 = $2`, sub.UserID, sub.Phone)
	return res, err
}
