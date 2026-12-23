package pricing

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: a quote never holds up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser deletes the person's quotes, with the notes they wrote on them. An order carries its own
// copy of the bill.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	err := res.Exec(ctx, tx, "quotes", `DELETE FROM quotes WHERE user_id = $1`, sub.UserID)
	return res, err
}
