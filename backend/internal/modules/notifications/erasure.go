package notifications

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: messages never hold up a deletion.
func (s *service) ErasureHolds(context.Context, pgx.Tx, erasure.Subject) ([]erasure.Hold, error) {
	return nil, nil
}

// EraseUser deletes the inbox, the push subscriptions and every WhatsApp message to the person,
// sent or waiting. A send job that finds its message gone does nothing.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	for _, st := range []struct {
		name, sql string
		args      []any
	}{
		{"notification_deliveries", `DELETE FROM notification_deliveries WHERE notification_id IN
			(SELECT id FROM notifications WHERE user_id = $1)`, []any{sub.UserID}},
		{"notifications", `DELETE FROM notifications WHERE user_id = $1`, []any{sub.UserID}},
		{"push_subscriptions", `DELETE FROM push_subscriptions WHERE user_id = $1`, []any{sub.UserID}},
		{"outbound_messages", `DELETE FROM outbound_messages m WHERE m.to_e164 = $2 OR (m.recipient_type = 'CUSTOMER'
			AND EXISTS (SELECT 1 FROM orders o WHERE o.id = m.order_id AND o.customer_id = $1))`, []any{sub.UserID, sub.Phone}},
	} {
		if err := res.Exec(ctx, tx, st.name, st.sql, st.args...); err != nil {
			return res, err
		}
	}
	return res, nil
}
