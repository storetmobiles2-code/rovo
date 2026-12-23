package identity

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// GrantRestaurantRole gives a member an owner or staff role on a restaurant inside the caller's
// transaction (used when ops approve an application, doc 12 §2.3). An existing live grant is
// reused. It returns the user_roles id.
func (s *service) GrantRestaurantRole(ctx context.Context, tx pgx.Tx, userID, restaurantID uuid.UUID, role auth.Role, grantedBy uuid.UUID) (uuid.UUID, error) {
	if role != auth.RoleRestaurantOwner && role != auth.RoleRestaurantStaff {
		return uuid.Nil, apperr.Internal(nil)
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM user_roles
		WHERE user_id = $1 AND role = $2 AND restaurant_id = $3 AND revoked_at IS NULL`, userID, string(role), restaurantID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, err
	}
	id = s.deps.IDs.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, restaurant_id, granted_by, granted_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, userID, string(role), restaurantID, grantedBy, s.deps.Clock.Now())
	if db.IsCheckViolation(err) {
		// RIDER and RESTAURANT_* are mutually exclusive on one member (12 AUTH-D02).
		return uuid.Nil, apperr.Conflict(apperr.CodeConflict, "This person is a rider and cannot also run a restaurant.")
	}
	return id, err
}

// GrantRiderRole gives a member the RIDER role in a city (doc 12 §2.3). An existing live grant is
// reused. It returns the user_roles id.
func (s *service) GrantRiderRole(ctx context.Context, tx pgx.Tx, userID, cityID, grantedBy uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM user_roles
		WHERE user_id = $1 AND role = 'RIDER' AND city_id = $2 AND revoked_at IS NULL`, userID, cityID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, err
	}
	id = s.deps.IDs.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, city_id, granted_by, granted_at)
		VALUES ($1, $2, 'RIDER', $3, $4, $5)`, id, userID, cityID, grantedBy, s.deps.Clock.Now())
	if db.IsCheckViolation(err) {
		// RIDER and RESTAURANT_* are mutually exclusive on one member (12 AUTH-D02).
		return uuid.Nil, apperr.Conflict(apperr.CodeConflict, "This person runs a restaurant and cannot also be a rider.")
	}
	return id, err
}

// RevokeRiderRole ends the member's live RIDER grants.
func (s *service) RevokeRiderRole(ctx context.Context, tx pgx.Tx, userID, revokedBy uuid.UUID, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE user_roles SET revoked_at = $3, revoked_by = $2, revoke_reason = $4
		WHERE user_id = $1 AND role = 'RIDER' AND revoked_at IS NULL`, userID, revokedBy, s.deps.Clock.Now(), reason)
	return err
}
