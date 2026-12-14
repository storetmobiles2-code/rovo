package users

import (
	"context"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

func (s *service) Address(ctx context.Context, userID, addressID uuid.UUID) (Address, error) {
	var (
		a        Address
		building *string
		locality *uuid.UUID
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT id, house_no, building_street, landmark, locality_id, pin_code::text,
		       ST_Y(location::geometry), ST_X(location::geometry)
		  FROM customer_addresses WHERE id = $1 AND user_id = $2`, addressID, userID).
		Scan(&a.ID, &a.HouseNo, &building, &a.Landmark, &locality, &a.PinCode, &a.Lat, &a.Lng)
	if db.IsNoRows(err) {
		return Address{}, apperr.NotFound("Address not found.")
	}
	if err != nil {
		return Address{}, err
	}
	if building != nil {
		a.BuildingStreet = *building
	}
	if locality != nil {
		a.LocalityID = *locality
	}
	return a, nil
}

func (s *service) CODStanding(ctx context.Context, userID uuid.UUID) (CODStanding, error) {
	var (
		status     string
		firstOrder bool
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT cod_status, first_order_at IS NULL FROM customer_profiles WHERE user_id = $1`,
		userID).Scan(&status, &firstOrder)
	if db.IsNoRows(err) {
		// No profile yet: a new customer, who has never ordered.
		return CODStanding{FirstOrder: true}, nil
	}
	if err != nil {
		return CODStanding{}, err
	}
	return CODStanding{Disabled: status != "ENABLED", FirstOrder: firstOrder}, nil
}
