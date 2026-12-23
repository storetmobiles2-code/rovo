package ordering

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ledger"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/pricing"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

const noteMax = 200

// Place creates a cash-on-delivery order (doc 13 O-02). The stored quote is priced again first:
// if the bill or what can be ordered changed, the customer gets 409 QUOTE_CHANGED with a fresh
// quote to review, so they never pay a total they did not see.
func (s *service) Place(ctx context.Context, req PlaceRequest) (Order, error) {
	return s.place(ctx, req, nil)
}

// place is Place with a hook that runs inside the placement transaction with the new order, so
// the HTTP layer can store its idempotent response atomically with the order.
func (s *service) place(ctx context.Context, req PlaceRequest, complete func(tx pgx.Tx, o Order) error) (Order, error) {
	if err := validatePlace(req); err != nil {
		return Order{}, err
	}
	pr, ok := s.deps.Service(app.ServicePricing).(pricing.Service)
	if !ok {
		return Order{}, fmt.Errorf("ordering: pricing service not wired")
	}
	oq, err := pr.OrderQuote(ctx, req.QuoteID, req.UserID)
	if err != nil {
		return Order{}, err
	}
	if oq.PaymentMethod != pricing.MethodCOD {
		return Order{}, apperr.Unprocessable(apperr.CodeFeatureDisabled,
			"Online payment is not available yet. Please choose cash on delivery.")
	}
	if !oq.IsOrderable {
		return Order{}, s.quoteChanged(ctx, pr, oq, req.Locale)
	}
	fresh, err := pr.Reprice(ctx, oq, req.Locale, false)
	if err != nil {
		return Order{}, err
	}
	if !fresh.IsOrderable || fresh.Bill.Payable.AmountPaise != oq.TotalPaise {
		return Order{}, s.quoteChanged(ctx, pr, oq, req.Locale)
	}

	us, ok := s.deps.Service(app.ServiceUsers).(users.Service)
	if !ok {
		return Order{}, fmt.Errorf("ordering: users service not wired")
	}
	addr, err := us.Address(ctx, req.UserID, oq.AddressID)
	if err != nil {
		return Order{}, err
	}
	me, err := us.Me(ctx, req.UserID)
	if err != nil {
		return Order{}, err
	}
	cat, ok := s.deps.Service(app.ServiceCatalog).(catalog.Service)
	if !ok {
		return Order{}, fmt.Errorf("ordering: catalog service not wired")
	}
	rest, err := cat.Restaurant(ctx, oq.RestaurantID, nil)
	if err != nil {
		return Order{}, err
	}
	now := s.deps.Clock.Now()
	var plan ledger.CommissionPlan
	if led, ok := s.deps.Service(app.ServiceLedger).(ledger.Service); ok {
		if plan, err = led.CommissionPlan(ctx, oq.RestaurantID, now); err != nil {
			return Order{}, err
		}
	}
	if !plan.Found && s.deps.Logger != nil {
		s.deps.Logger.Warn("ordering: outlet has no commission plan; recording 0", "restaurant_id", oq.RestaurantID)
	}

	amounts, err := sumCharges(oq.Charges, oq.TotalPaise)
	if err != nil {
		return Order{}, err
	}
	restSnap, err := json.Marshal(map[string]any{
		"id": rest.ID, "name": rest.Name, "nameI18n": rest.NameI18n, "addressLine": rest.AddressLine,
		"location": rest.Location,
	})
	if err != nil {
		return Order{}, err
	}
	addrSnap, err := json.Marshal(map[string]any{
		"houseNo": addr.HouseNo, "buildingStreet": addr.BuildingStreet, "landmark": addr.Landmark,
		"pinCode": addr.PinCode, "location": map[string]float64{"lat": addr.Lat, "lng": addr.Lng},
		"customerFirstName": firstName(me.FullName),
	})
	if err != nil {
		return Order{}, err
	}

	orderID := s.deps.IDs.NewID()
	eta := now.Add(time.Duration(oq.ETAMinutes.MaxMinutes) * time.Minute)
	var commissionPlan *uuid.UUID
	if plan.Found {
		commissionPlan = &plan.ID
	}
	var out Order
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		inserted := false
		for attempt := 0; attempt < 5 && !inserted; attempt++ {
			tag, err := tx.Exec(ctx, `INSERT INTO orders (id, code, city_id, zone_id, customer_id, restaurant_id, quote_id,
				  status, payment_method, payment_status, item_total_paise, packaging_paise, delivery_fee_paise,
				  platform_fee_paise, small_cart_fee_paise, discount_paise, tax_paise, tax_included_paise, round_off_paise,
				  total_paise, coupon_code, fee_config_id, commission_plan_id, commission_bps, restaurant_snapshot,
				  delivery_address_snapshot, pickup_location, drop_location, straight_distance_m, est_road_distance_m,
				  customer_note, delivery_instructions, promised_eta_at, eta_at, placed_at, client_app, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,'PLACED','COD','COD_DUE',$8,$9,$10,$11,$12,0,$13,$14,$15,$16,$17,$18,$19,$20,
				  $21::jsonb,$22::jsonb, ST_SetSRID(ST_MakePoint($23,$24),4326)::geography,
				  ST_SetSRID(ST_MakePoint($25,$26),4326)::geography, $27,$28,$29,$30,$31,$31,$32,$33,$32,$32)
				ON CONFLICT (code) DO NOTHING`,
				orderID, s.deps.IDs.OrderCode(), oq.CityID, oq.ZoneID, req.UserID, oq.RestaurantID, oq.ID,
				amounts.item, amounts.packaging, amounts.delivery, amounts.platform, amounts.smallCart, amounts.tax,
				amounts.taxIncluded, amounts.roundOff, oq.TotalPaise, nullIfEmpty(oq.CouponCode), oq.FeeConfigID,
				commissionPlan, plan.Bps, string(restSnap), string(addrSnap), rest.Location.Lng, rest.Location.Lat,
				addr.Lng, addr.Lat, oq.StraightM, oq.RoadM, nullIfEmpty(req.CustomerNote),
				nullIfEmpty(req.DeliveryInstructions), eta, now, nullIfEmpty(req.ClientApp))
			if err != nil {
				if db.IsUniqueViolation(err, "ux_orders__quote") {
					return apperr.Conflict(apperr.CodeQuoteAlreadyUsed, "This quote was already used for an order.")
				}
				return err
			}
			inserted = tag.RowsAffected() == 1
		}
		if !inserted {
			return fmt.Errorf("ordering: could not draw a free order code")
		}
		if err := pr.ConsumeQuote(ctx, tx, oq.ID, orderID); err != nil {
			return err
		}
		if err := s.insertLines(ctx, tx, orderID, oq); err != nil {
			return err
		}
		r, err := loadOrder(ctx, tx, orderID, false)
		if err != nil {
			return err
		}
		actor := actor{kind: "CUSTOMER", id: &req.UserID, role: "CUSTOMER"}
		if err := s.history(ctx, tx, r, "", change{to: StatusPlaced, command: "Place", actor: actor}, now); err != nil {
			return err
		}
		if err := s.deps.Queue.EnqueueTx(ctx, tx, AcceptLadderArgs{OrderID: orderID}, s.timerOpts(now.Add(AcceptWindow))); err != nil {
			return err
		}
		itemCount := 0
		for _, l := range oq.Lines {
			if l.Billed {
				itemCount += l.Quantity
			}
		}
		if err := s.publish(ctx, tx, r, EventOrderPlaced, "OrderPlaced", actor, map[string]any{
			"orderId": r.ID, "code": r.Code, "restaurantId": r.RestaurantID, "customerId": r.CustomerID,
			"paymentMethod": r.PaymentMethod, "totalPaise": r.Total, "itemCount": itemCount, "placedAt": now,
			"acceptBy": now.Add(AcceptWindow),
		}, "order.placed"); err != nil {
			return err
		}
		if out, err = s.customerView(ctx, tx, r, req.Locale); err != nil {
			return err
		}
		if complete != nil {
			return complete(tx, out)
		}
		return nil
	})
	if err != nil {
		return Order{}, err
	}
	return out, nil
}

// quoteChanged answers 409 QUOTE_CHANGED with a fresh, stored quote the customer can review and
// order with.
func (s *service) quoteChanged(ctx context.Context, pr pricing.Service, oq pricing.OrderQuote, locale string) error {
	e := apperr.Conflict(apperr.CodeQuoteChanged, "Your bill has changed. Please review it before ordering.")
	fresh, err := pr.Reprice(ctx, oq, locale, true)
	if err != nil {
		return err
	}
	return e.With("quote", fresh)
}

func validatePlace(req PlaceRequest) error {
	var fields []apperr.FieldError
	if strings.TrimSpace(req.QuoteID) == "" {
		fields = append(fields, apperr.FieldError{Field: "quoteId", Code: "REQUIRED", Detail: "is required"})
	}
	if len([]rune(req.CustomerNote)) > noteMax {
		fields = append(fields, apperr.FieldError{Field: "customerNote", Code: "TOO_LONG", Detail: "at most 200 characters"})
	}
	if len([]rune(req.DeliveryInstructions)) > noteMax {
		fields = append(fields, apperr.FieldError{Field: "deliveryInstructions", Code: "TOO_LONG",
			Detail: "at most 200 characters"})
	}
	if len(fields) > 0 {
		return apperr.Validation(fields...)
	}
	return nil
}

type orderAmounts struct {
	item, packaging, delivery, platform, smallCart, tax, taxIncluded, roundOff int64
}

// sumCharges splits the quote's bill lines into the order's amount columns and checks that the
// lines add up to the total the customer saw.
func sumCharges(charges []pricing.Charge, total int64) (orderAmounts, error) {
	var a orderAmounts
	var sum int64
	for _, c := range charges {
		if c.Included {
			if c.Component == pricing.CompTax {
				a.taxIncluded += c.Amount
			}
			continue
		}
		sum += c.Amount
		switch c.Component {
		case pricing.CompItemTotal:
			a.item += c.Amount
		case pricing.CompPackaging:
			a.packaging += c.Amount
		case pricing.CompDeliveryFee:
			a.delivery += c.Amount
		case pricing.CompPlatformFee:
			a.platform += c.Amount
		case pricing.CompSmallCartFee:
			a.smallCart += c.Amount
		case pricing.CompTax:
			a.tax += c.Amount
		case pricing.CompRoundOff:
			a.roundOff += c.Amount
		default:
			// Coupons are not offered at launch; a discount line here would be a pricing bug.
			return a, fmt.Errorf("ordering: unexpected bill line %s", c.Component)
		}
	}
	if sum != total {
		return a, fmt.Errorf("ordering: bill lines add up to %d, total is %d", sum, total)
	}
	return a, nil
}

// insertLines copies the billed cart lines and the bill onto the order.
func (s *service) insertLines(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, oq pricing.OrderQuote) error {
	lineNo := 0
	for _, l := range oq.Lines {
		if !l.Billed {
			continue
		}
		lineNo++
		addons, err := json.Marshal(l.Addons)
		if err != nil {
			return err
		}
		i18n, err := json.Marshal(nonNilMap(l.NameI18n))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (id, order_id, line_no, menu_item_id, variant_id, name,
			  name_i18n, variant_name, veg_type, addons_snapshot, unit_price_paise, quantity, packaging_paise, line_total_paise)
			VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10::jsonb,$11,$12,$13,$14)`,
			s.deps.IDs.NewID(), orderID, lineNo, l.MenuItemID, l.VariantID, l.Name, string(i18n), l.VariantName,
			l.VegType, string(addons), l.UnitPrice.AmountPaise, l.Quantity, l.PackagingPaise*int64(l.Quantity),
			l.LineTotal.AmountPaise); err != nil {
			return err
		}
	}
	if lineNo == 0 {
		return apperr.Unprocessable(apperr.CodeQuoteChanged, "Nothing in this cart can be ordered.")
	}
	for i, c := range oq.Charges {
		labels, err := json.Marshal(map[string]string{"te": pricing.Label(c, "te", oq.RoadM)})
		if err != nil {
			return err
		}
		var taxType, taxed *string
		var rate, base *int64
		if c.Component == pricing.CompTax {
			t, tc, r, b := c.TaxType, string(c.Taxed), c.RateBps, c.TaxablePaise
			taxType, taxed, rate, base = &t, &tc, &r, &b
		}
		if _, err := tx.Exec(ctx, `INSERT INTO order_charges (id, order_id, line_no, component, label, label_i18n,
			  amount_paise, tax_type, taxed_component, tax_rate_bps, taxable_base_paise, is_included, collected_for)
			VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13)`,
			s.deps.IDs.NewID(), orderID, i+1, string(c.Component), pricing.Label(c, "en", oq.RoadM), string(labels),
			c.Amount, taxType, taxed, rate, base, c.Included, collectedFor(c.Component)); err != nil {
			return err
		}
	}
	return nil
}

// collectedFor says on whose behalf a bill line is collected (doc 14 §4).
func collectedFor(c pricing.BillComponent) string {
	switch c {
	case pricing.CompTax:
		return "GOVERNMENT"
	case pricing.CompDeliveryFee, pricing.CompPlatformFee, pricing.CompSmallCartFee, pricing.CompRoundOff:
		return "PLATFORM"
	}
	return "RESTAURANT"
}

func firstName(full *string) string {
	if full == nil {
		return ""
	}
	f := strings.Fields(*full)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func nullIfEmpty(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
