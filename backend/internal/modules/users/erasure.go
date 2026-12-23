package users

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: a profile never holds up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser deletes the saved addresses and the profile, and empties the users row. The row stays
// because orders, consents and audit entries point to it; the phone number is free to sign up
// again as a new person.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	if err := res.Exec(ctx, tx, "customer_addresses", `DELETE FROM customer_addresses WHERE user_id = $1`, sub.UserID); err != nil {
		return res, err
	}
	if err := res.Exec(ctx, tx, "customer_profiles", `DELETE FROM customer_profiles WHERE user_id = $1`, sub.UserID); err != nil {
		return res, err
	}
	err := res.Exec(ctx, tx, "users", `UPDATE users SET status = 'ANONYMIZED', status_reason = 'ACCOUNT_DELETED',
		anonymized_at = $2, phone_e164 = NULL, phone_verified_at = NULL, email = NULL, email_verified_at = NULL,
		full_name = NULL, home_city_id = NULL, adult_declared_at = NULL, last_active_at = NULL
		WHERE id = $1`, sub.UserID, sub.Now)
	return res, err
}
