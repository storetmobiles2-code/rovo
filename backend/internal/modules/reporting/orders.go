package reporting

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// boardRoles may read the order board (doc 34 §1 admin; screen A-02).
var boardRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminSupport, auth.RoleAdminFinance}

// Order board views.
const (
	ViewLive   = "LIVE"   // not yet delivered or closed
	ViewToday  = "TODAY"  // placed today in the city
	ViewIssues = "ISSUES" // cancelled, rejected or undeliverable today
)

var liveStatuses = []string{"PLACED", "ACCEPTED", "PREPARING", "READY_FOR_PICKUP", "PICKED_UP"}

// AdminOrderRow is one line of the order board.
type AdminOrderRow struct {
	ID                uuid.UUID   `json:"id"`
	Code              string      `json:"code"`
	CityID            uuid.UUID   `json:"cityId"`
	Status            string      `json:"status"`
	PaymentMethod     string      `json:"paymentMethod"`
	Total             money.Money `json:"total"`
	RestaurantID      uuid.UUID   `json:"restaurantId"`
	RestaurantName    string      `json:"restaurantName"`
	CustomerFirstName string      `json:"customerFirstName"`
	PlacedAt          *time.Time  `json:"placedAt"`
	DeliveredAt       *time.Time  `json:"deliveredAt"`
	ClosedAt          *time.Time  `json:"closedAt"`
	DeliveryStatus    *string     `json:"deliveryStatus"`
	RiderName         *string     `json:"riderName"`
}

// AdminOrder is the order view ops use to answer a call: what was ordered, where it stands, who
// has it and which WhatsApp alerts went out.
type AdminOrder struct {
	AdminOrderRow
	CancelReasonCode *string `json:"cancelReasonCode"`
	CancelledByRole  *string `json:"cancelledByRole"`
	CancelNote       *string `json:"cancelNote"`
	FaultParty       *string `json:"faultParty"`
	// RestaurantOwed is what the restaurant gets for an order ops closed without a delivery.
	RestaurantOwed *money.Money `json:"restaurantOwed"`
	// CustomerID and CustomerCODOff let ops give a customer cash on delivery back (R5).
	CustomerID     uuid.UUID  `json:"customerId"`
	CustomerCODOff bool       `json:"customerCodOff"`
	DeliveryID     *uuid.UUID `json:"deliveryId"`
	// UndeliverableRequest is the rider's open request to give up on the delivery (doc 13 D-11).
	UndeliverableRequest *AdminOrderRequest  `json:"undeliverableRequest"`
	CustomerNote         *string             `json:"customerNote"`
	Items                []AdminOrderItem    `json:"items"`
	Amounts              AdminOrderAmounts   `json:"amounts"`
	History              []AdminOrderStep    `json:"history"`
	Messages             []AdminOrderMessage `json:"messages"`
}

// AdminOrderRequest is a rider's open undeliverable request, with what ops weigh it against.
type AdminOrderRequest struct {
	ReasonCode   string     `json:"reasonCode"`
	Note         *string    `json:"note"`
	RequestedAt  time.Time  `json:"requestedAt"`
	CallAttempts int        `json:"callAttempts"`
	AtDropAt     *time.Time `json:"atDropAt"`
}

// AdminOrderItem is one ordered line.
type AdminOrderItem struct {
	Name        string      `json:"name"`
	VariantName *string     `json:"variantName"`
	Quantity    int         `json:"quantity"`
	LineTotal   money.Money `json:"lineTotal"`
}

// AdminOrderAmounts is the bill.
type AdminOrderAmounts struct {
	ItemTotal   money.Money `json:"itemTotal"`
	Packaging   money.Money `json:"packaging"`
	DeliveryFee money.Money `json:"deliveryFee"`
	PlatformFee money.Money `json:"platformFee"`
	Discount    money.Money `json:"discount"`
	Tax         money.Money `json:"tax"`
	Total       money.Money `json:"total"`
}

// AdminOrderStep is one status change.
type AdminOrderStep struct {
	FromStatus *string   `json:"fromStatus"`
	ToStatus   string    `json:"toStatus"`
	ActorType  string    `json:"actorType"`
	ReasonCode *string   `json:"reasonCode"`
	Note       *string   `json:"note"`
	At         time.Time `json:"at"`
}

// AdminOrderMessage is one WhatsApp alert about the order. The phone number is not shown.
type AdminOrderMessage struct {
	RecipientType string     `json:"recipientType"`
	Template      string     `json:"template"`
	Status        string     `json:"status"`
	LastError     *string    `json:"lastError"`
	CreatedAt     time.Time  `json:"createdAt"`
	SentAt        *time.Time `json:"sentAt"`
}

func boardAllowed(p *auth.Principal) error {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(boardRoles...) {
		return apperr.Forbidden(apperr.CodeForbidden, "You cannot view orders.")
	}
	return nil
}

const boardSelect = `SELECT o.id, o.code, o.city_id, o.status, o.payment_method, o.total_paise, o.restaurant_id,
	  COALESCE(rs.name, o.restaurant_snapshot->>'name', ''),
	  COALESCE(o.delivery_address_snapshot->>'customerFirstName', ''),
	  o.placed_at, o.delivered_at, o.closed_at, d.status, ru.full_name
	FROM orders o
	LEFT JOIN restaurants rs ON rs.id = o.restaurant_id
	LEFT JOIN deliveries d ON d.order_id = o.id
	LEFT JOIN riders rd ON rd.id = d.rider_id
	LEFT JOIN users ru ON ru.id = rd.user_id`

func scanBoard(row pgx.Row, r *AdminOrderRow) error {
	var total int64
	if err := row.Scan(&r.ID, &r.Code, &r.CityID, &r.Status, &r.PaymentMethod, &total, &r.RestaurantID, &r.RestaurantName,
		&r.CustomerFirstName, &r.PlacedAt, &r.DeliveredAt, &r.ClosedAt, &r.DeliveryStatus, &r.RiderName); err != nil {
		return err
	}
	r.Total = money.INR(money.Paise(total))
	return nil
}

// AdminOrders lists up to 200 orders in the admin's cities for one view, newest first. q matches
// the order code.
func (s *service) AdminOrders(ctx context.Context, p *auth.Principal, cityID uuid.UUID, view, q string) ([]AdminOrderRow, error) {
	if err := boardAllowed(p); err != nil {
		return nil, err
	}
	if view == "" {
		view = ViewLive
	}
	if view != ViewLive && view != ViewToday && view != ViewIssues {
		return nil, apperr.Validation(apperr.FieldError{Field: "view", Code: "INVALID_ENUM", Detail: "LIVE, TODAY or ISSUES"})
	}
	if cityID != uuid.Nil && len(p.CityScopes) > 0 && !p.InCityScope(cityID) {
		return nil, apperr.NotFound("City not found.")
	}
	var cities []uuid.UUID
	switch {
	case cityID != uuid.Nil:
		cities = []uuid.UUID{cityID}
	case len(p.CityScopes) > 0:
		cities = p.CityScopes
	}
	// "Today" is the city's day; every launch city is in Asia/Kolkata, so one day start serves.
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	where := ` WHERE ($1::uuid[] IS NULL OR o.city_id = ANY($1))
	  AND ($3 = '' OR o.code ILIKE '%' || $3 || '%')`
	switch view {
	case ViewLive:
		where += ` AND o.status = ANY($4) AND $2::timestamptz IS NOT NULL`
	case ViewToday:
		where += ` AND o.placed_at >= $2 AND $4::text[] IS NOT NULL`
	case ViewIssues:
		where += ` AND o.status IN ('CANCELLED','REJECTED','UNDELIVERABLE') AND o.closed_at >= $2 AND $4::text[] IS NOT NULL`
	}
	rows, err := s.deps.Pool.Query(ctx, boardSelect+where+` ORDER BY o.placed_at DESC NULLS LAST, o.id LIMIT 200`,
		cities, dayStart, strings.ToUpper(strings.TrimSpace(q)), liveStatuses)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminOrderRow{}
	for rows.Next() {
		var r AdminOrderRow
		if err := scanBoard(rows, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AdminOrder returns one order with its lines, bill, history and alerts.
func (s *service) AdminOrder(ctx context.Context, p *auth.Principal, id uuid.UUID) (AdminOrder, error) {
	if err := boardAllowed(p); err != nil {
		return AdminOrder{}, err
	}
	var o AdminOrder
	err := scanBoard(s.deps.Pool.QueryRow(ctx, boardSelect+` WHERE o.id = $1`, id), &o.AdminOrderRow)
	if db.IsNoRows(err) || (err == nil && len(p.CityScopes) > 0 && !p.InCityScope(o.CityID)) {
		return AdminOrder{}, apperr.NotFound("Order not found.")
	}
	if err != nil {
		return AdminOrder{}, err
	}
	var (
		item, pack, fee, plat, small, disc, tax int64
		owed                                    *int64
		reqReason                               *string
		reqAt                                   *time.Time
		req                                     AdminOrderRequest
	)
	if err := s.deps.Pool.QueryRow(ctx, `SELECT o.cancel_reason_code, o.cancelled_by_role, o.cancel_reason_text, o.fault_party,
		  o.restaurant_net_paise, o.customer_id, COALESCE(cp.cod_status = 'DISABLED', false), o.customer_note, o.item_total_paise,
		  o.packaging_paise, o.delivery_fee_paise, o.platform_fee_paise, o.small_cart_fee_paise, o.discount_paise, o.tax_paise,
		  d.id, d.undeliverable_requested_at, d.undeliverable_reason_code, d.undeliverable_note, COALESCE(d.call_attempts, 0), d.at_drop_at
		FROM orders o LEFT JOIN deliveries d ON d.order_id = o.id
		LEFT JOIN customer_profiles cp ON cp.user_id = o.customer_id
		WHERE o.id = $1`, id).Scan(&o.CancelReasonCode, &o.CancelledByRole, &o.CancelNote, &o.FaultParty, &owed,
		&o.CustomerID, &o.CustomerCODOff, &o.CustomerNote, &item, &pack, &fee, &plat, &small, &disc, &tax,
		&o.DeliveryID, &reqAt, &reqReason, &req.Note, &req.CallAttempts, &req.AtDropAt); err != nil {
		return AdminOrder{}, err
	}
	if owed != nil && (o.Status == "CANCELLED" || o.Status == "UNDELIVERABLE") {
		m := money.INR(money.Paise(*owed))
		o.RestaurantOwed = &m
	}
	if o.DeliveryStatus != nil && *o.DeliveryStatus == "AT_DROP" && reqAt != nil && reqReason != nil {
		req.RequestedAt, req.ReasonCode = *reqAt, *reqReason
		o.UndeliverableRequest = &req
	}
	inr := func(p int64) money.Money { return money.INR(money.Paise(p)) }
	o.Amounts = AdminOrderAmounts{ItemTotal: inr(item), Packaging: inr(pack), DeliveryFee: inr(fee),
		PlatformFee: inr(plat + small), Discount: inr(disc), Tax: inr(tax), Total: o.Total}

	o.Items, o.History, o.Messages = []AdminOrderItem{}, []AdminOrderStep{}, []AdminOrderMessage{}
	rows, err := s.deps.Pool.Query(ctx, `SELECT name, variant_name, quantity, line_total_paise FROM order_items
		WHERE order_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return AdminOrder{}, err
	}
	for rows.Next() {
		var it AdminOrderItem
		var total int64
		if err := rows.Scan(&it.Name, &it.VariantName, &it.Quantity, &total); err != nil {
			rows.Close()
			return AdminOrder{}, err
		}
		it.LineTotal = inr(total)
		o.Items = append(o.Items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AdminOrder{}, err
	}
	rows, err = s.deps.Pool.Query(ctx, `SELECT from_status, to_status, actor_type, reason_code, reason_text, occurred_at
		FROM order_status_history WHERE order_id = $1 ORDER BY seq`, id)
	if err != nil {
		return AdminOrder{}, err
	}
	for rows.Next() {
		var st AdminOrderStep
		if err := rows.Scan(&st.FromStatus, &st.ToStatus, &st.ActorType, &st.ReasonCode, &st.Note, &st.At); err != nil {
			rows.Close()
			return AdminOrder{}, err
		}
		o.History = append(o.History, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AdminOrder{}, err
	}
	rows, err = s.deps.Pool.Query(ctx, `SELECT recipient_type, template, status, last_error, created_at, sent_at
		FROM outbound_messages WHERE order_id = $1 ORDER BY created_at, recipient_type`, id)
	if err != nil {
		return AdminOrder{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var m AdminOrderMessage
		if err := rows.Scan(&m.RecipientType, &m.Template, &m.Status, &m.LastError, &m.CreatedAt, &m.SentAt); err != nil {
			return AdminOrder{}, err
		}
		o.Messages = append(o.Messages, m)
	}
	return o, rows.Err()
}

func adminRead(roles []auth.Role, fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		httpx.Require(roles...)(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, httpx.Principal(r))
		})(w, r)
	}
}

type orderList struct {
	Items []AdminOrderRow `json:"items"`
}

func (s *service) handleAdminOrders(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	q := r.URL.Query()
	var city uuid.UUID
	if v := q.Get("cityId"); v != "" {
		var err error
		if city, err = uuid.Parse(v); err != nil {
			httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "cityId", Code: "INVALID_FORMAT", Detail: "a city id"}))
			return
		}
	}
	rows, err := s.AdminOrders(r.Context(), p, city, strings.ToUpper(q.Get("view")), q.Get("q"))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, orderList{Items: rows})
}

func (s *service) handleAdminOrder(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	id, err := uuid.Parse(r.PathValue("orderId"))
	if err != nil {
		httpx.Error(w, r, apperr.NotFound("Order not found."))
		return
	}
	o, err := s.AdminOrder(r.Context(), p, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}
