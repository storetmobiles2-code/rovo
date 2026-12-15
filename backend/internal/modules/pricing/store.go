package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// feeConfig is the fee_configs row a quote is priced with (the slabs, road factor, radius and ETA
// parameters come from the geo module's resolution of the same row).
type feeConfig struct {
	FeeParams
	CODEnabled            bool
	CODMaxOrderPaise      int64
	CODFirstOrderMaxPaise int64
}

func (s *service) loadFeeConfig(ctx context.Context, id uuid.UUID) (feeConfig, error) {
	var (
		f     feeConfig
		slabs []byte
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT delivery_fee_slabs, free_delivery_min_order_paise, platform_fee_paise,
		       small_cart_threshold_paise, small_cart_fee_paise, round_payable_to_rupee,
		       cod_enabled, cod_max_order_paise, cod_first_order_max_paise
		  FROM fee_configs WHERE id = $1`, id).
		Scan(&slabs, &f.FreeDeliveryMinOrderPaise, &f.PlatformFeePaise, &f.SmallCartThresholdPaise, &f.SmallCartFeePaise,
			&f.RoundToRupee, &f.CODEnabled, &f.CODMaxOrderPaise, &f.CODFirstOrderMaxPaise)
	if err != nil {
		return feeConfig{}, fmt.Errorf("pricing: fee config %s: %w", id, err)
	}
	if err := json.Unmarshal(slabs, &f.Slabs); err != nil {
		return feeConfig{}, fmt.Errorf("pricing: fee config %s slabs: %w", id, err)
	}
	return f, nil
}

// taxCategoryFood is the tax category of menu items and their packaging (BR-FEE-007).
const taxCategoryFood = "RESTAURANT_SERVICE"

// loadTaxRules returns the customer-bill tax rules in force at now: the food rules of the
// RESTAURANT_SERVICE category and the DEFAULT rules for the platform's fees.
func (s *service) loadTaxRules(ctx context.Context, now time.Time) ([]TaxRule, error) {
	rows, err := s.deps.Pool.Query(ctx, `SELECT component, rate_bps, split, price_inclusive FROM tax_rules
		WHERE country_code = 'IN' AND effective_from <= $1 AND (effective_to IS NULL OR effective_to > $1)
		  AND ((component IN ('ITEM_TOTAL','PACKAGING') AND tax_category = $2)
		    OR (component IN ('DELIVERY_FEE','PLATFORM_FEE','SMALL_CART_FEE') AND tax_category = 'DEFAULT'))
		ORDER BY component`, now, taxCategoryFood)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaxRule
	for rows.Next() {
		var t TaxRule
		if err := rows.Scan(&t.Component, &t.RateBps, &t.Split, &t.Inclusive); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// storedQuoteRow is what insertQuote writes.
type storedQuoteRow struct {
	id, userID, cityID, restaurantID, zoneID, addressID, feeConfigID uuid.UUID
	menuVersion                                                      int
	paymentMethod, couponCode                                        string
	inputLines, pricedLines, charges, issues                         []byte
	inputHash                                                        []byte
	straightM, roadM, etaMin, etaMax                                 int
	totalPaise                                                       int64
	orderable                                                        bool
	expiresAt, createdAt                                             time.Time
}

func (s *service) insertQuote(ctx context.Context, q storedQuoteRow) error {
	var coupon *string
	if q.couponCode != "" {
		coupon = &q.couponCode
	}
	_, err := s.deps.Pool.Exec(ctx, `INSERT INTO quotes (id, user_id, city_id, restaurant_id, menu_version, zone_id,
		  address_id, payment_method, coupon_code, fee_config_id, input_lines, input_hash, priced_lines, charges,
		  straight_distance_m, est_road_distance_m, eta_min_minutes, eta_max_minutes, total_paise, issues,
		  is_orderable, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13::jsonb,$14::jsonb,$15,$16,$17,$18,$19,$20::jsonb,$21,$22,$23)`,
		q.id, q.userID, q.cityID, q.restaurantID, q.menuVersion, q.zoneID, q.addressID, q.paymentMethod, coupon,
		q.feeConfigID, string(q.inputLines), q.inputHash, string(q.pricedLines), string(q.charges),
		q.straightM, q.roadM, q.etaMin, q.etaMax, q.totalPaise, string(q.issues), q.orderable, q.expiresAt, q.createdAt)
	return err
}

func (s *service) StoredQuote(ctx context.Context, token string, userID uuid.UUID) (StoredQuote, error) {
	// Every failure that could reveal another user's quote reads as "not found".
	notFound := apperr.NotFound("Quote not found.")
	id, mac, ok := parseQuoteID(token)
	if !ok || userID == uuid.Nil {
		return StoredQuote{}, notFound
	}
	var (
		q        StoredQuote
		consumed *time.Time
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT id, user_id, restaurant_id, address_id, fee_config_id, menu_version,
		       payment_method, total_paise, is_orderable, expires_at, consumed_at
		  FROM quotes WHERE id = $1`, id).
		Scan(&q.ID, &q.UserID, &q.RestaurantID, &q.AddressID, &q.FeeConfigID, &q.MenuVersion, &q.PaymentMethod,
			&q.TotalPaise, &q.IsOrderable, &q.ExpiresAt, &consumed)
	if db.IsNoRows(err) {
		return StoredQuote{}, notFound
	}
	if err != nil {
		return StoredQuote{}, err
	}
	if q.UserID != userID || !verifyQuoteMAC(s.signKey, q.ID, userID, q.ExpiresAt, mac) {
		return StoredQuote{}, notFound
	}
	if consumed != nil {
		return StoredQuote{}, apperr.Conflict(apperr.CodeQuoteAlreadyUsed, "This quote was already used for an order.")
	}
	if !s.deps.Clock.Now().Before(q.ExpiresAt) {
		return StoredQuote{}, apperr.Conflict(apperr.CodeQuoteExpired, "Your bill has expired. Please review it again.")
	}
	return q, nil
}

func (s *service) OrderQuote(ctx context.Context, token string, userID uuid.UUID) (OrderQuote, error) {
	sq, err := s.StoredQuote(ctx, token, userID)
	if err != nil {
		return OrderQuote{}, err
	}
	q := OrderQuote{StoredQuote: sq}
	var (
		coupon                *string
		input, lines, charges []byte
	)
	err = s.deps.Pool.QueryRow(ctx, `SELECT city_id, zone_id, coupon_code::text, straight_distance_m, est_road_distance_m,
		       eta_min_minutes, eta_max_minutes, input_lines, priced_lines, charges
		  FROM quotes WHERE id = $1`, sq.ID).
		Scan(&q.CityID, &q.ZoneID, &coupon, &q.StraightM, &q.RoadM, &q.ETAMinutes.MinMinutes, &q.ETAMinutes.MaxMinutes,
			&input, &lines, &charges)
	if err != nil {
		return OrderQuote{}, err
	}
	if coupon != nil {
		q.CouponCode = *coupon
	}
	if err := json.Unmarshal(input, &q.Input); err != nil {
		return OrderQuote{}, fmt.Errorf("pricing: quote %s input: %w", sq.ID, err)
	}
	if err := json.Unmarshal(lines, &q.Lines); err != nil {
		return OrderQuote{}, fmt.Errorf("pricing: quote %s lines: %w", sq.ID, err)
	}
	if err := json.Unmarshal(charges, &q.Charges); err != nil {
		return OrderQuote{}, fmt.Errorf("pricing: quote %s charges: %w", sq.ID, err)
	}
	return q, nil
}

func (s *service) ConsumeQuote(ctx context.Context, tx pgx.Tx, quoteID, orderID uuid.UUID) error {
	tag, err := tx.Exec(ctx, `UPDATE quotes SET consumed_at = $3, order_id = $2 WHERE id = $1 AND consumed_at IS NULL`,
		quoteID, orderID, s.deps.Clock.Now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict(apperr.CodeQuoteAlreadyUsed, "This quote was already used for an order.")
	}
	return nil
}

// quoteRetention is how long an expired, unused quote is kept (doc 10 §16: 24 h).
const quoteRetention = 24 * time.Hour

// SweepQuotes deletes unused quotes that expired more than quoteRetention ago, in batches.
func (s *service) SweepQuotes(ctx context.Context, batch int) (int64, error) {
	tag, err := s.deps.Pool.Exec(ctx, `DELETE FROM quotes WHERE id IN (
		SELECT id FROM quotes WHERE consumed_at IS NULL AND expires_at < $1 LIMIT $2)`,
		s.deps.Clock.Now().Add(-quoteRetention), batch)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
