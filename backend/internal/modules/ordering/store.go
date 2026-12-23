package ordering

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/pricing"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// orderRow is the part of an orders row the module reads back.
type orderRow struct {
	ID, CityID, CustomerID, RestaurantID uuid.UUID
	Code                                 string
	Status                               Status
	Version                              int
	PaymentMethod, PaymentStatus         string
	ItemTotal, Packaging, DiscountRest   int64
	Total                                int64
	CommissionBps                        int
	RestaurantSnap, AddressSnap          []byte
	CustomerNote, Instructions           *string
	PrepMin                              *int
	ETAAt, PlacedAt, AcceptedAt          *time.Time
	PreparingAt, ReadyAt                 *time.Time
	CancelReason, FaultParty             *string
	RestaurantNet, CommissionKept        *int64 // set when an order ends without a delivery
	PlacedVia                            string
	CreatedAt                            time.Time
}

const orderCols = `id, city_id, customer_id, restaurant_id, code, status, version, payment_method, payment_status,
	item_total_paise, packaging_paise, discount_restaurant_paise, total_paise, commission_bps, restaurant_snapshot,
	delivery_address_snapshot, customer_note, delivery_instructions, prep_time_min, eta_at, placed_at, accepted_at,
	preparing_at, ready_at, cancel_reason_code, fault_party, restaurant_net_paise, commission_paise,
	placed_via, created_at`

type scanner interface{ Scan(dest ...any) error }

func scanOrder(row scanner) (orderRow, error) {
	var r orderRow
	err := row.Scan(&r.ID, &r.CityID, &r.CustomerID, &r.RestaurantID, &r.Code, &r.Status, &r.Version, &r.PaymentMethod,
		&r.PaymentStatus, &r.ItemTotal, &r.Packaging, &r.DiscountRest, &r.Total, &r.CommissionBps, &r.RestaurantSnap,
		&r.AddressSnap, &r.CustomerNote, &r.Instructions, &r.PrepMin, &r.ETAAt, &r.PlacedAt, &r.AcceptedAt,
		&r.PreparingAt, &r.ReadyAt, &r.CancelReason, &r.FaultParty, &r.RestaurantNet, &r.CommissionKept,
		&r.PlacedVia, &r.CreatedAt)
	return r, err
}

var errOrderNotFound = apperr.NotFound("Order not found.")

// loadOrder reads one order. lock takes the row lock for a state change.
func loadOrder(ctx context.Context, q db.Querier, id uuid.UUID, lock bool) (orderRow, error) {
	sql := `SELECT ` + orderCols + ` FROM orders WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := scanOrder(q.QueryRow(ctx, sql, id))
	if db.IsNoRows(err) {
		return r, errOrderNotFound
	}
	return r, err
}

func queryOrders(ctx context.Context, q db.Querier, sql string, args ...any) ([]orderRow, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []orderRow
	for rows.Next() {
		r, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// restaurantSnap is what an order keeps about its outlet (orders.restaurant_snapshot).
type restaurantSnap struct {
	ID          uuid.UUID         `json:"id"`
	Name        string            `json:"name"`
	NameI18n    map[string]string `json:"nameI18n"`
	AddressLine string            `json:"addressLine"`
}

func (r orderRow) restaurant() RestaurantRef {
	var snap restaurantSnap
	_ = json.Unmarshal(r.RestaurantSnap, &snap)
	if snap.NameI18n == nil {
		snap.NameI18n = map[string]string{}
	}
	return RestaurantRef{ID: r.RestaurantID, Name: snap.Name, NameI18n: snap.NameI18n}
}

func (r orderRow) summary() OrderSummary {
	return OrderSummary{ID: r.ID, Code: r.Code, Status: r.Status, Restaurant: r.restaurant(),
		Total: money.INR(money.Paise(r.Total)), PaymentMethod: r.PaymentMethod, CreatedAt: r.CreatedAt}
}

// customerFirstName is the only part of the customer's identity an outlet sees.
func (r orderRow) customerFirstName() string {
	var snap struct {
		Name string `json:"customerFirstName"`
	}
	_ = json.Unmarshal(r.AddressSnap, &snap)
	if snap.Name == "" {
		return "Customer"
	}
	return snap.Name
}

// publicReason is the cancel reason the customer and the outlet may see. A suspicion of fraud is
// for ops only.
func (r orderRow) publicReason() *string {
	if r.CancelReason != nil && *r.CancelReason == "FRAUD_SUSPECTED" {
		other := "ADMIN_OTHER"
		return &other
	}
	return r.CancelReason
}

// foodValue is what the outlet charges for the food (doc 13 §6.2).
func (r orderRow) foodValue() int64 { return r.ItemTotal + r.Packaging - r.DiscountRest }

func (r orderRow) commissionOn(food int64) int64 {
	return int64(money.Paise(food).MulBps(int64(r.CommissionBps)))
}

// earnings estimates the outlet's share: food value less commission (doc 13 §6.2). For an order
// that ended without a delivery it is what was decided then, which is nothing unless the food had
// been made.
func (r orderRow) earnings() Earnings {
	food := r.foodValue()
	commission := r.commissionOn(food)
	net := food - commission
	if r.Status.failed() {
		net, commission = 0, 0
		if r.RestaurantNet != nil {
			net = *r.RestaurantNet
		}
		if r.CommissionKept != nil {
			commission = *r.CommissionKept
		}
	}
	return Earnings{FoodValue: money.INR(money.Paise(food)), Commission: money.INR(money.Paise(commission)),
		Net: money.INR(money.Paise(net))}
}

// cancellable applies the customer cancellation rules (doc 13 §6.1) at now.
func (r orderRow) cancellable(now time.Time) Cancellable {
	c := Cancellable{ReasonCodes: []string{}}
	switch r.Status {
	case StatusPlaced:
		c.Allowed = true
	case StatusAccepted, StatusPreparing:
		if r.PlacedAt != nil {
			until := r.PlacedAt.Add(CancelGrace)
			if now.Before(until) {
				c.Allowed, c.FreeUntil = true, &until
			}
		}
	}
	if c.Allowed {
		c.ReasonCodes = CustomerCancelReasons
	}
	return c
}

// items reads the order lines of the given orders.
func items(ctx context.Context, q db.Querier, ids []uuid.UUID) (map[uuid.UUID][]pricing.QuoteLine, error) {
	out := make(map[uuid.UUID][]pricing.QuoteLine, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT order_id, line_no, menu_item_id, variant_id, name, name_i18n, variant_name,
		       veg_type, addons_snapshot, unit_price_paise, quantity, line_total_paise
		  FROM order_items WHERE order_id = ANY($1) ORDER BY order_id, line_no`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			orderID     uuid.UUID
			l           pricing.QuoteLine
			menuItem    *uuid.UUID
			addons      []byte
			unit, total int64
			qty         int
		)
		if err := rows.Scan(&orderID, &l.LineNo, &menuItem, &l.VariantID, &l.Name, &l.NameI18n, &l.VariantName,
			&l.VegType, &addons, &unit, &qty, &total); err != nil {
			return nil, err
		}
		if menuItem != nil {
			l.MenuItemID = *menuItem
		}
		if err := json.Unmarshal(addons, &l.Addons); err != nil {
			return nil, fmt.Errorf("ordering: order %s addons: %w", orderID, err)
		}
		if l.Addons == nil {
			l.Addons = []pricing.QuoteAddon{}
		}
		if l.NameI18n == nil {
			l.NameI18n = map[string]string{}
		}
		l.Quantity, l.Available = qty, true
		l.UnitPrice, l.LineTotal = money.INR(money.Paise(unit)), money.INR(money.Paise(total))
		out[orderID] = append(out[orderID], l)
	}
	return out, rows.Err()
}

// bill reads the order's charge lines in the customer's language.
func bill(ctx context.Context, q db.Querier, r orderRow, locale string) (pricing.Bill, error) {
	b := pricing.Bill{Lines: []pricing.BillLine{}, Payable: money.INR(money.Paise(r.Total)), Savings: money.INR(0)}
	rows, err := q.Query(ctx, `SELECT component, label, label_i18n, amount_paise, is_included, tax_type, tax_rate_bps,
		       taxed_component, funded_by
		  FROM order_charges WHERE order_id = $1 ORDER BY line_no`, r.ID)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			l               pricing.BillLine
			i18n            map[string]string
			amount          int64
			taxType, taxed  *string
			rate            *int64
			component, desc string
		)
		if err := rows.Scan(&component, &desc, &i18n, &amount, &l.IsIncluded, &taxType, &rate, &taxed,
			&l.FundedBy); err != nil {
			return b, err
		}
		l.Component, l.Label, l.Amount = pricing.BillComponent(component), desc, money.INR(money.Paise(amount))
		if t, ok := i18n[locale]; ok && t != "" {
			l.Label = t
		}
		if taxType != nil && rate != nil {
			td := &pricing.TaxDetail{Type: *taxType, RateBps: *rate}
			if taxed != nil {
				td.TaxedComponent = pricing.BillComponent(*taxed)
			}
			l.Tax = td
		}
		if l.Component == pricing.CompDiscount {
			b.Savings = money.INR(b.Savings.Paise() - money.Paise(amount))
		}
		b.Lines = append(b.Lines, l)
	}
	return b, rows.Err()
}

func timeline(ctx context.Context, q db.Querier, orderID uuid.UUID) ([]TimelineEntry, error) {
	rows, err := q.Query(ctx, `SELECT to_status, occurred_at FROM order_status_history
		 WHERE order_id = $1 ORDER BY seq`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TimelineEntry{}
	for rows.Next() {
		var e TimelineEntry
		if err := rows.Scan(&e.Status, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// customerView builds the customer's view of an order.
func (s *service) customerView(ctx context.Context, q db.Querier, r orderRow, locale string) (Order, error) {
	its, err := items(ctx, q, []uuid.UUID{r.ID})
	if err != nil {
		return Order{}, err
	}
	b, err := bill(ctx, q, r, locale)
	if err != nil {
		return Order{}, err
	}
	tl, err := timeline(ctx, q, r.ID)
	if err != nil {
		return Order{}, err
	}
	addr := map[string]any{}
	if err := json.Unmarshal(r.AddressSnap, &addr); err != nil {
		return Order{}, fmt.Errorf("ordering: order %s address: %w", r.ID, err)
	}
	o := Order{
		OrderSummary: r.summary(), Version: r.Version, PaymentStatus: r.PaymentStatus, Items: its[r.ID], Bill: b,
		DeliveryAddress: addr, ETAAt: r.ETAAt, Timeline: tl, Cancellable: r.cancellable(s.deps.Clock.Now()),
		CancelReasonCode: r.publicReason(), PlacedVia: r.PlacedVia, CustomerNote: r.CustomerNote,
		Instructions: r.Instructions, PrepTimeMinutes: r.PrepMin,
	}
	if o.Items == nil {
		o.Items = []pricing.QuoteLine{}
	}
	if !r.Status.live() {
		o.ETAAt = nil
	}
	return o, nil
}

// partnerViews builds the outlet's view of the given orders.
func partnerViews(ctx context.Context, q db.Querier, rows []orderRow) ([]PartnerOrder, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	its, err := items(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]PartnerOrder, len(rows))
	for i, r := range rows {
		p := PartnerOrder{
			ID: r.ID, Code: r.Code, Status: r.Status, Version: r.Version, PrepTimeMinutes: r.PrepMin,
			Items: its[r.ID], CustomerFirstName: r.customerFirstName(), CustomerNote: r.CustomerNote,
			PaymentMethod: r.PaymentMethod, Total: money.INR(money.Paise(r.Total)), Earnings: r.earnings(),
			CancelReasonCode: r.publicReason(),
		}
		if p.Items == nil {
			p.Items = []pricing.QuoteLine{}
		}
		if r.PlacedAt != nil {
			p.PlacedAt = *r.PlacedAt
			if r.Status == StatusPlaced {
				by := r.PlacedAt.Add(AcceptWindow)
				p.AcceptBy = &by
			}
		} else {
			p.PlacedAt = r.CreatedAt
		}
		if r.AcceptedAt != nil && r.PrepMin != nil {
			by := r.AcceptedAt.Add(time.Duration(*r.PrepMin) * time.Minute)
			p.ReadyBy = &by
		}
		out[i] = p
	}
	return out, nil
}

// partnerViewStatuses maps an inbox tab to the statuses it lists (doc 05 §4).
var partnerViewStatuses = map[string][]Status{
	"NEW":       {StatusPlaced},
	"PREPARING": {StatusAccepted, StatusPreparing},
	"READY":     {StatusReadyForPickup},
	"OUT":       {StatusPickedUp},
	"HISTORY":   {StatusDelivered, StatusRejected, StatusCancelled, StatusUndeliverable},
}

func statusList(ss []Status) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = "'" + string(s) + "'"
	}
	return strings.Join(parts, ",")
}

// failed reports whether an order in this status ended without a delivery.
func (s Status) failed() bool {
	switch s {
	case StatusCancelled, StatusRejected, StatusUndeliverable, StatusPaymentFailed:
		return true
	}
	return false
}

// live reports whether an order in this status is still running.
func (s Status) live() bool {
	switch s {
	case StatusPendingPayment, StatusPlaced, StatusAccepted, StatusPreparing, StatusReadyForPickup, StatusPickedUp:
		return true
	}
	return false
}
