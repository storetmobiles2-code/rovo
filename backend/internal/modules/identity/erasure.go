package identity

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: sign-in data never holds up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser signs the person out everywhere and deletes their devices, roles and codes. The
// wrong-code counters and a running lockout stay until they expire: they hold a keyed hash of the
// number, and removing them would let someone get more guesses by deleting an account.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	for _, st := range []struct {
		name, sql string
		arg       any
	}{
		{"sessions", `DELETE FROM sessions WHERE user_id = $1`, sub.UserID}, // refresh tokens go with them
		{"devices", `DELETE FROM devices WHERE user_id = $1`, sub.UserID},
		{"user_roles", `DELETE FROM user_roles WHERE user_id = $1`, sub.UserID},
		{"phone_change_requests", `DELETE FROM phone_change_requests WHERE user_id = $1`, sub.UserID},
		// A code that another request is checking right now belongs to a new sign-in; it is left to
		// that request, which otherwise would deadlock with this one.
		{"otp_challenges", `DELETE FROM otp_challenges WHERE id IN
			(SELECT id FROM otp_challenges WHERE phone_e164 = $1 FOR UPDATE SKIP LOCKED)`, sub.Phone},
	} {
		if err := res.Exec(ctx, tx, st.name, st.sql, st.arg); err != nil {
			return res, err
		}
	}
	return res, nil
}
