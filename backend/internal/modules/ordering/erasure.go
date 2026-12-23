package ordering

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// liveOrder matches an order that somebody still has to act on.
const liveOrder = `o.status IN ('PENDING_PAYMENT','PLACED','ACCEPTED','PREPARING','READY_FOR_PICKUP','PICKED_UP')`

// ErasureHolds: the person's own order, or an order at an outlet they own, is not finished. New
// orders need a key-share lock on the customer's users row, which the caller holds FOR UPDATE.
func (s *service) ErasureHolds(ctx context.Context, tx pgx.Tx, sub erasure.Subject) ([]erasure.Hold, error) {
	var own, outlet bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = $1 AND `+liveOrder+`),
		EXISTS (SELECT 1 FROM orders o JOIN restaurant_users ru ON ru.restaurant_id = o.restaurant_id
		         WHERE ru.user_id = $1 AND ru.status = 'ACTIVE' AND ru.role = 'RESTAURANT_OWNER' AND `+liveOrder+`)`,
		sub.UserID).Scan(&own, &outlet); err != nil {
		return nil, err
	}
	var holds []erasure.Hold
	if own {
		holds = append(holds, erasure.HoldOpenOrder)
	}
	if outlet {
		holds = append(holds, erasure.HoldOutletOrder)
	}
	return holds, nil
}

// EraseUser keeps the person's orders, which are tax records, and takes the person out of them:
// the address becomes the PIN code and the middle of the nearest locality, and every free text
// they wrote is removed. The delivery code column stays non-null where its check needs it.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	if err := res.Exec(ctx, tx, "orders.address_and_notes", `
		WITH area AS (
		  SELECT o.id, coalesce(l.centroid, c.centroid) AS point, l.name AS locality
		    FROM orders o JOIN cities c ON c.id = o.city_id
		    LEFT JOIN LATERAL (SELECT centroid, name FROM localities WHERE city_id = o.city_id
		                        ORDER BY centroid <-> o.drop_location LIMIT 1) l ON true
		   WHERE o.customer_id = $1)
		UPDATE orders o SET
		  drop_location = area.point,
		  delivery_address_snapshot = jsonb_build_object(
		    'houseNo', '', 'buildingStreet', '', 'landmark', '', 'customerFirstName', '',
		    'pinCode', coalesce(o.delivery_address_snapshot->>'pinCode', ''), 'locality', area.locality,
		    'location', jsonb_build_object('lat', ST_Y(area.point::geometry), 'lng', ST_X(area.point::geometry))),
		  customer_note = NULL, delivery_instructions = NULL,
		  delivery_code_enc = CASE WHEN o.requires_delivery_code THEN ''::bytea END, delivery_code_key_id = NULL,
		  cancel_reason_text = CASE WHEN o.cancelled_by_role = 'CUSTOMER' THEN NULL ELSE o.cancel_reason_text END
		 FROM area WHERE area.id = o.id`, sub.UserID); err != nil {
		return res, err
	}
	err := res.Exec(ctx, tx, "order_items.note", `UPDATE order_items i SET note = NULL FROM orders o
		WHERE o.id = i.order_id AND o.customer_id = $1 AND i.note IS NOT NULL`, sub.UserID)
	return res, err
}
