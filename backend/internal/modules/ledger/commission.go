package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

func (s *service) CommissionPlan(ctx context.Context, restaurantID uuid.UUID, at time.Time) (CommissionPlan, error) {
	p := CommissionPlan{Found: true}
	err := s.deps.Pool.QueryRow(ctx, `SELECT id, commission_bps FROM commission_plans
		 WHERE restaurant_id = $1 AND effective_from <= $2 AND (effective_to IS NULL OR effective_to > $2)`,
		restaurantID, at).Scan(&p.ID, &p.Bps)
	if db.IsNoRows(err) {
		return CommissionPlan{}, nil
	}
	return p, err
}
