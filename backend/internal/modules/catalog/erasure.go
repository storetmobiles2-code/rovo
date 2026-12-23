package catalog

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
)

var _ erasure.Participant = (*service)(nil)

// ownedAlone lists the outlets the person ($1) owns with nobody else, that are still open cases.
const ownedAlone = `SELECT r.id FROM restaurants r JOIN restaurant_users ru ON ru.restaurant_id = r.id
	 WHERE ru.user_id = $1 AND ru.role = 'RESTAURANT_OWNER' AND ru.status = 'ACTIVE' AND r.status <> 'OFFBOARDED'
	   AND NOT EXISTS (SELECT 1 FROM restaurant_users o WHERE o.restaurant_id = r.id AND o.user_id <> $1
	                    AND o.role = 'RESTAURANT_OWNER' AND o.status = 'ACTIVE')`

// ErasureHolds: the person is the only owner of an outlet that is live. The outlets stay locked,
// so ops cannot approve or reopen one while its owner leaves.
func (s *service) ErasureHolds(ctx context.Context, tx pgx.Tx, sub erasure.Subject) ([]erasure.Hold, error) {
	rows, err := tx.Query(ctx, `SELECT status FROM restaurants WHERE id IN (`+ownedAlone+`) ORDER BY id FOR UPDATE`, sub.UserID)
	if err != nil {
		return nil, err
	}
	statuses, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, st := range statuses {
		if st == StatusActive {
			return []erasure.Hold{erasure.HoldActiveOutlet}, nil
		}
	}
	return nil, nil
}

// EraseUser takes the person out of every outlet. An outlet nobody else owns is closed for good.
// One that was once approved keeps its business record (name, address, licence, approved
// documents) without the owner's contact; one that never opened keeps only its name.
func (s *service) EraseUser(ctx context.Context, tx pgx.Tx, sub erasure.Subject) (erasure.Result, error) {
	var res erasure.Result
	rows, err := tx.Query(ctx, ownedAlone, sub.UserID)
	if err != nil {
		return res, err
	}
	closing, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return res, err
	}
	for _, st := range []struct{ name, sql string }{
		{"restaurants.owner_contact", `UPDATE restaurants SET status = 'OFFBOARDED', status_reason = 'OWNER_ACCOUNT_DELETED',
			accepting_orders = false, phone_e164 = NULL, email = NULL, review_note = NULL, version = version + 1
			WHERE id = ANY($1)`},
		{"restaurants.never_approved", `UPDATE restaurants r SET address_line = '', landmark = NULL, legal_name = NULL,
			description = NULL, fssai_license_no = NULL, fssai_valid_until = NULL, gstin = NULL, pan_enc = NULL, pan_last4 = NULL,
			pii_key_id = NULL, logo_file_id = NULL, cover_file_id = NULL,
			location = coalesce((SELECT l.centroid FROM localities l WHERE l.city_id = r.city_id ORDER BY l.centroid <-> r.location LIMIT 1),
			                    (SELECT c.centroid FROM cities c WHERE c.id = r.city_id))
			WHERE r.id = ANY($1) AND r.approved_at IS NULL`},
		{"menu_items.never_approved_images", `UPDATE menu_items mi SET image_file_id = NULL FROM restaurants r
			WHERE r.id = mi.restaurant_id AND r.id = ANY($1) AND r.approved_at IS NULL`},
		{"restaurant_kyc_documents.not_approved", `DELETE FROM restaurant_kyc_documents d USING restaurants r
			WHERE r.id = d.restaurant_id AND r.id = ANY($1)
			  AND NOT (r.approved_at IS NOT NULL AND d.status IN ('APPROVED','EXPIRED'))`},
	} {
		if err := res.Exec(ctx, tx, st.name, st.sql, closing); err != nil {
			return res, err
		}
	}
	for _, st := range []struct{ name, sql string }{
		{"restaurant_devices", `DELETE FROM restaurant_devices WHERE user_id = $1`},
		{"restaurant_users", `DELETE FROM restaurant_users WHERE user_id = $1`},
		{"staff_invites", `DELETE FROM staff_invites WHERE accepted_by = $1`},
	} {
		if err := res.Exec(ctx, tx, st.name, st.sql, sub.UserID); err != nil {
			return res, err
		}
	}
	if err := res.Exec(ctx, tx, "leads", `DELETE FROM leads WHERE phone_e164 = $1`, sub.Phone); err != nil {
		return res, err
	}

	// Whatever is still in use by an outlet stays, including a menu photo this person uploaded for
	// an outlet that carries on without them.
	rows, err = tx.Query(ctx, `SELECT f.id FROM file_objects f WHERE f.owner_user_id = $1 AND (
		   EXISTS (SELECT 1 FROM restaurant_kyc_documents d WHERE d.file_id = f.id)
		OR EXISTS (SELECT 1 FROM restaurants r WHERE r.logo_file_id = f.id OR r.cover_file_id = f.id)
		OR EXISTS (SELECT 1 FROM menu_items mi WHERE mi.image_file_id = f.id))`, sub.UserID)
	if err != nil {
		return res, err
	}
	res.KeepFiles, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return res, err
}
