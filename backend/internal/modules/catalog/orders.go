package catalog

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// The hooks below let the ordering module act on an outlet when an order changes (doc 13 O-06 to
// O-08). Each runs inside the order transition's transaction.

func (s *service) OrderAccess(ctx context.Context, userID, restaurantID uuid.UUID) error {
	_, err := s.operator(ctx, s.deps.Pool, userID, restaurantID, false)
	return err
}

func (s *service) MissedOrder(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID, pauseFor time.Duration) error {
	// The first miss in a row pauses the outlet for pauseFor; a second one closes it until the
	// owner resumes (R1). An outlet already closed by its owner stays closed.
	until := s.deps.Clock.Now().Add(pauseFor)
	_, err := tx.Exec(ctx, `UPDATE restaurants
		   SET consecutive_missed_orders = consecutive_missed_orders + 1,
		       pause_reason = 'AUTO_MISSED_ORDERS', paused_by_user_id = NULL,
		       paused_until = CASE WHEN consecutive_missed_orders = 0 THEN $2::timestamptz END,
		       accepting_orders = CASE WHEN consecutive_missed_orders = 0 THEN accepting_orders ELSE false END
		 WHERE id = $1`, restaurantID, until)
	return err
}

func (s *service) OrderAccepted(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE restaurants SET consecutive_missed_orders = 0
		 WHERE id = $1 AND consecutive_missed_orders <> 0`, restaurantID)
	return err
}

func (s *service) PickupContact(ctx context.Context, restaurantID uuid.UUID) (PickupContact, error) {
	var c PickupContact
	err := s.deps.Pool.QueryRow(ctx, `SELECT coalesce(phone_e164, ''), address_line, landmark FROM restaurants WHERE id = $1`,
		restaurantID).Scan(&c.Phone, &c.AddressLine, &c.Landmark)
	if db.IsNoRows(err) {
		return c, apperr.NotFound("Restaurant not found.")
	}
	return c, err
}

func (s *service) BusyPause(ctx context.Context, tx pgx.Tx, restaurantID, userID uuid.UUID, d time.Duration) error {
	_, err := tx.Exec(ctx, `UPDATE restaurants SET pause_reason = 'TOO_MANY_ORDERS', paused_by_user_id = $2,
		       paused_until = $3 WHERE id = $1`, restaurantID, userID, s.deps.Clock.Now().Add(d))
	return err
}

func (s *service) ItemsOutOfStock(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID, itemIDs []uuid.UUID) error {
	if len(itemIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE menu_items SET is_available = false, unavailable_until = NULL
		 WHERE restaurant_id = $1 AND id = ANY($2) AND archived_at IS NULL`, restaurantID, itemIDs)
	return err
}
