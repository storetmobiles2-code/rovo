package ratings

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: ratings never hold up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser deletes what the person wrote and keeps their scores without a name.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	if err := res.Exec(ctx, tx, "reviews", `DELETE FROM reviews WHERE rating_id IN
		(SELECT id FROM ratings WHERE rater_user_id = $1)`, sub.UserID); err != nil {
		return res, err
	}
	err := res.Exec(ctx, tx, "ratings.rater", `UPDATE ratings SET rater_user_id = NULL WHERE rater_user_id = $1`, sub.UserID)
	return res, err
}
