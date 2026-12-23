package dispatch

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ErasureHolds: the rider is on a delivery or holds cash. Giving a rider an order or cash updates
// the rider_availability row, which stays locked here until the account is gone.
func (s *service) ErasureHolds(ctx context.Context, tx pgx.Tx, sub erasure.Subject) ([]erasure.Hold, error) {
	var riderID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM riders WHERE user_id = $1 FOR UPDATE`, sub.UserID).Scan(&riderID)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var (
		active int
		cash   int64
	)
	err = tx.QueryRow(ctx, `SELECT active_delivery_count, cash_in_hand_paise FROM rider_availability
		WHERE rider_id = $1 FOR UPDATE`, riderID).Scan(&active, &cash)
	if err != nil && !db.IsNoRows(err) { // an applicant has no availability yet
		return nil, err
	}
	var delivering bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE rider_id = $1
		AND status IN ('OFFERED','ASSIGNED','AT_RESTAURANT','PICKED_UP','AT_DROP'))`, riderID).Scan(&delivering); err != nil {
		return nil, err
	}
	var holds []erasure.Hold
	if active > 0 || delivering {
		holds = append(holds, erasure.HoldActiveDelivery)
	}
	if cash > 0 {
		holds = append(holds, erasure.HoldCashInHand)
	}
	return holds, nil
}

// EraseUser removes the person from deliveries they received, and closes and empties their rider
// record. The row itself stays: deliveries and cash records point to it. Approved documents of a
// rider who was approved are kept as the law requires; all others go with their images.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	if err := res.Exec(ctx, tx, "deliveries.drop_location", `UPDATE deliveries d SET drop_location =
		  coalesce((SELECT l.centroid FROM localities l WHERE l.city_id = d.city_id ORDER BY l.centroid <-> d.drop_location LIMIT 1),
		           (SELECT c.centroid FROM cities c WHERE c.id = d.city_id))
		 FROM orders o WHERE o.id = d.order_id AND o.customer_id = $1`, sub.UserID); err != nil {
		return res, err
	}
	if err := res.Exec(ctx, tx, "contact_tap_log", `DELETE FROM contact_tap_log WHERE actor_user_id = $1`, sub.UserID); err != nil {
		return res, err
	}

	var (
		riderID  uuid.UUID
		approved bool
	)
	err := tx.QueryRow(ctx, `SELECT id, approved_at IS NOT NULL FROM riders WHERE user_id = $1`, sub.UserID).Scan(&riderID, &approved)
	if db.IsNoRows(err) {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	for _, st := range []struct {
		name, sql string
		args      []any
	}{
		{"riders", `UPDATE riders SET status = 'OFFBOARDED', status_reason = 'ACCOUNT_DELETED', vehicle_reg_no = NULL,
			dl_number_enc = NULL, dl_last4 = NULL, dl_valid_until = NULL, pii_key_id = NULL, emergency_contact_name = NULL,
			emergency_contact_phone = NULL, legal_name = NULL, date_of_birth = NULL, gender = NULL, residential_state = NULL,
			residential_district = NULL, ss_portal_id_enc = NULL, ss_portal_id_last4 = NULL, version = version + 1
			WHERE id = $1`, []any{riderID}},
		{"rider_availability", `UPDATE rider_availability SET state = 'OFFLINE', offline_reason = 'LOGOUT', state_changed_at = $2,
			online_since = NULL, last_location = NULL, last_location_at = NULL, last_location_accuracy_m = NULL
			WHERE rider_id = $1`, []any{riderID, sub.Now}},
		{"delivery_offers.location", `UPDATE delivery_offers SET rider_location = NULL WHERE rider_id = $1`, []any{riderID}},
		{"rider_location_pings", `DELETE FROM rider_location_pings WHERE rider_id = $1`, []any{riderID}},
		{"rider_kyc_documents.not_approved", `DELETE FROM rider_kyc_documents WHERE rider_id = $1
			AND NOT ($2 AND status IN ('APPROVED','EXPIRED'))`, []any{riderID, approved}},
	} {
		if err := res.Exec(ctx, tx, st.name, st.sql, st.args...); err != nil {
			return res, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT file_id FROM rider_kyc_documents WHERE rider_id = $1`, riderID)
	if err != nil {
		return res, err
	}
	res.KeepFiles, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return res, err
}
