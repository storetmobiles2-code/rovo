package dispatch

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// Deliveries (doc 13 §4): one per accepted order, created UNASSIGNED in the accept transaction.
// Ops assign it to an online rider (D-06); the rider records arrived at the restaurant (D-07),
// picked up (D-08, which moves the order to PICKED_UP), arrived at the drop (D-09) and delivered
// (D-10, which delivers the order and, for cash on delivery, needs the exact amount). Ops can
// unassign before pickup (D-13). Cancelling the order cancels the delivery (D-15). Every change
// writes a delivery_status_history row; rider milestones carry the app's clientEventId as the
// command id, so a retried tap is answered with the current state, not applied twice.

// Delivery statuses.
const (
	DeliveryUnassigned   = "UNASSIGNED"
	DeliveryOffered      = "OFFERED"
	DeliveryAssigned     = "ASSIGNED"
	DeliveryAtRestaurant = "AT_RESTAURANT"
	DeliveryPickedUp     = "PICKED_UP"
	DeliveryAtDrop       = "AT_DROP"
	DeliveryDelivered    = "DELIVERED"
	DeliveryFailed       = "FAILED"
	DeliveryCancelled    = "CANCELLED"
)

var (
	activeStatuses   = []string{DeliveryAssigned, DeliveryAtRestaurant, DeliveryPickedUp, DeliveryAtDrop}
	openStatuses     = []string{DeliveryUnassigned, DeliveryOffered, DeliveryAssigned, DeliveryAtRestaurant, DeliveryPickedUp, DeliveryAtDrop}
	terminalStatuses = []string{DeliveryDelivered, DeliveryFailed, DeliveryCancelled}
	allStatuses      = append(slices.Clone(openStatuses), terminalStatuses...)

	errDeliveryNotFound = apperr.NotFound("Delivery not found.")
)

type actor struct {
	kind    string // RIDER, ADMIN, SYSTEM
	userID  *uuid.UUID
	riderID *uuid.UUID
}

var systemActor = actor{kind: "SYSTEM"}

// history appends one row to the delivery's status history. The caller holds the delivery's
// row lock, so seq cannot race.
func (s *service) history(ctx context.Context, tx pgx.Tx, deliveryID uuid.UUID, from *string, to, command string, a actor,
	reason *string, commandID *uuid.UUID, loc *LatLng, clientAt *time.Time) error {
	var lat, lng *float64
	if loc != nil {
		lat, lng = &loc.Lat, &loc.Lng
	}
	_, err := tx.Exec(ctx, `INSERT INTO delivery_status_history (id, delivery_id, seq, from_status, to_status, command,
		actor_type, actor_user_id, rider_id, location, reason_code, command_id, client_occurred_at, occurred_at)
		VALUES ($1, $2, (SELECT coalesce(max(seq), 0) + 1 FROM delivery_status_history WHERE delivery_id = $2), $3, $4, $5,
		        $6, $7, $8,
		        CASE WHEN $9::float8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($10, $9), 4326)::geography END,
		        $11, $12, $13, $14)`,
		s.deps.IDs.NewID(), deliveryID, from, to, command, a.kind, a.userID, a.riderID, lat, lng, reason, commandID,
		clientAt, s.deps.Clock.Now())
	return err
}

// OrderAccepted creates the order's delivery (D-01). Ready for assignment straight away: ops
// can line a rider up while the kitchen cooks.
func (s *service) OrderAccepted(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	ord, err := s.ordering()
	if err != nil {
		return err
	}
	o, err := ord.DeliveryOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	var cod int64
	if o.PaymentMethod == "COD" {
		cod = o.Total.AmountPaise
	}
	id := s.deps.IDs.NewID()
	tag, err := tx.Exec(ctx, `INSERT INTO deliveries (id, order_id, city_id, zone_id, restaurant_id, status,
		pickup_location, drop_location, est_road_distance_m, dispatch_after, cod_amount_paise)
		VALUES ($1, $2, $3, $4, $5, 'UNASSIGNED',
		        ST_SetSRID(ST_MakePoint($6, $7), 4326)::geography, ST_SetSRID(ST_MakePoint($8, $9), 4326)::geography,
		        $10, $11, $12)
		ON CONFLICT (order_id) DO NOTHING`,
		id, o.ID, o.CityID, o.ZoneID, o.RestaurantID, o.Pickup.Lng, o.Pickup.Lat, o.Drop.Lng, o.Drop.Lat,
		o.RoadDistanceM, s.deps.Clock.Now(), cod)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return s.history(ctx, tx, id, nil, DeliveryUnassigned, "Create", systemActor, nil, nil, nil, nil)
}

// LockDelivery locks the order's delivery ahead of a cancel, so the cancel and the rider's
// milestones take their row locks in the same order (doc 13 §7.1).
func (s *service) LockDelivery(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	_, err := s.lockDelivery(ctx, tx, `order_id = $1`, orderID)
	if apperr.IsCode(err, apperr.CodeNotFound) {
		return nil
	}
	return err
}

// OrderClosed cancels the order's open delivery and frees the rider who had it (D-15).
func (s *service) OrderClosed(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	var (
		id      uuid.UUID
		status  string
		riderID *uuid.UUID
	)
	err := tx.QueryRow(ctx, `SELECT id, status, rider_id FROM deliveries WHERE order_id = $1 FOR UPDATE`, orderID).
		Scan(&id, &status, &riderID)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil || slices.Contains(terminalStatuses, status) {
		return err
	}
	now := s.deps.Clock.Now()
	if _, err := tx.Exec(ctx, `UPDATE deliveries SET status = 'CANCELLED', cancelled_at = $2, close_reason_code = 'ORDER_CANCELLED',
		version = version + 1 WHERE id = $1`, id, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE delivery_offers SET status = 'REVOKED', close_reason = 'REVOKED_ORDER_CANCELLED',
		responded_at = $2 WHERE delivery_id = $1 AND status = 'PENDING'`, id, now); err != nil {
		return err
	}
	if riderID != nil && slices.Contains(activeStatuses, status) {
		if err := s.freeRider(ctx, tx, *riderID, 0); err != nil {
			return err
		}
	}
	reason := "ORDER_CANCELLED"
	return s.history(ctx, tx, id, &status, DeliveryCancelled, "OrderCancelled", systemActor, &reason, nil, nil, nil)
}

// freeRider ends a rider's delivery: they go back to AVAILABLE with cod added to their cash.
func (s *service) freeRider(ctx context.Context, tx pgx.Tx, riderID uuid.UUID, cod int64) error {
	_, err := tx.Exec(ctx, `UPDATE rider_availability a SET
		active_delivery_count = 0,
		state = CASE WHEN a.state = 'ON_DELIVERY' THEN 'AVAILABLE' ELSE a.state END,
		state_changed_at = CASE WHEN a.state = 'ON_DELIVERY' THEN $3 ELSE a.state_changed_at END,
		cash_in_hand_paise = a.cash_in_hand_paise + $2,
		cod_blocked = a.cash_in_hand_paise + $2 >= coalesce(r.cash_limit_paise, $4)
		FROM riders r WHERE r.id = a.rider_id AND a.rider_id = $1`, riderID, cod, s.deps.Clock.Now(), int64(DefaultCashLimit))
	return err
}

// ---- Views ----

// RiderDelivery is the rider's view of their delivery (openapi RiderDelivery). Phone numbers
// are only filled while the rider needs them: the restaurant's until pickup, the customer's from
// pickup until handover. The app shows call buttons, never the numbers.
type RiderDelivery struct {
	ID                   uuid.UUID   `json:"id"`
	OrderID              uuid.UUID   `json:"orderId"`
	OrderCode            string      `json:"orderCode"`
	Status               string      `json:"status"`
	Version              int         `json:"version"`
	Pickup               PickupView  `json:"pickup"`
	Drop                 DropView    `json:"drop"`
	COD                  CODView     `json:"cod"`
	RequiresDeliveryCode bool        `json:"requiresDeliveryCode"`
	DistanceM            int         `json:"distanceM"`
	Milestones           []Milestone `json:"milestones"`
	// Undeliverable is the state of a handover that is not working out (D-11).
	Undeliverable RiderUndeliverable `json:"undeliverable"`
}

// PickupView is where the rider collects the food.
type PickupView struct {
	RestaurantName string  `json:"restaurantName"`
	Address        string  `json:"address"`
	Landmark       *string `json:"landmark"`
	Location       LatLng  `json:"location"`
	Phone          *string `json:"phone"`
	OrderStatus    string  `json:"orderStatus"`
	ItemCount      int     `json:"itemCount"`
}

// DropView is where the rider hands the food over.
type DropView struct {
	CustomerFirstName  string  `json:"customerFirstName"`
	HouseNo            string  `json:"houseNo"`
	BuildingStreet     *string `json:"buildingStreet"`
	Landmark           string  `json:"landmark"`
	Locality           *string `json:"locality"`
	PinCode            string  `json:"pinCode"`
	Location           LatLng  `json:"location"`
	ContactPhoneMasked string  `json:"contactPhoneMasked"`
	ContactPhone       *string `json:"contactPhone"`
	Instructions       *string `json:"instructions"`
}

// CODView is the cash to collect at the door.
type CODView struct {
	Required bool        `json:"required"`
	Amount   money.Money `json:"amount"`
}

// Milestone is one step the delivery has passed.
type Milestone struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

type deliveryRow struct {
	id, orderID, cityID uuid.UUID
	riderID             *uuid.UUID
	status              string
	version             int
	cod                 int64
	distanceM           int
	undeliverable       bool // the rider has an open undeliverable request
}

func (s *service) lockDelivery(ctx context.Context, tx pgx.Tx, where string, args ...any) (deliveryRow, error) {
	var d deliveryRow
	err := tx.QueryRow(ctx, `SELECT id, order_id, city_id, rider_id, status, version, cod_amount_paise, est_road_distance_m,
		undeliverable_requested_at IS NOT NULL FROM deliveries WHERE `+where+` FOR UPDATE`, args...).
		Scan(&d.id, &d.orderID, &d.cityID, &d.riderID, &d.status, &d.version, &d.cod, &d.distanceM, &d.undeliverable)
	if db.IsNoRows(err) {
		return d, errDeliveryNotFound
	}
	return d, err
}

func (s *service) riderView(ctx context.Context, q db.Querier, deliveryID uuid.UUID) (RiderDelivery, error) {
	var (
		v       RiderDelivery
		cod     int64
		created time.Time
	)
	err := q.QueryRow(ctx, `SELECT id, order_id, status, version, cod_amount_paise, requires_delivery_code,
		est_road_distance_m, created_at FROM deliveries WHERE id = $1`, deliveryID).
		Scan(&v.ID, &v.OrderID, &v.Status, &v.Version, &cod, &v.RequiresDeliveryCode, &v.DistanceM, &created)
	if db.IsNoRows(err) {
		return v, errDeliveryNotFound
	}
	if err != nil {
		return v, err
	}
	v.COD = CODView{Required: cod > 0, Amount: money.INR(money.Paise(cod))}
	ord, err := s.ordering()
	if err != nil {
		return v, err
	}
	o, err := ord.DeliveryOrder(ctx, q, v.OrderID)
	if err != nil {
		return v, err
	}
	v.OrderCode = o.Code
	v.Pickup = PickupView{RestaurantName: o.RestaurantName, Location: LatLng(o.Pickup), OrderStatus: string(o.Status), ItemCount: o.ItemCount}
	v.Drop = DropView{CustomerFirstName: o.CustomerFirstName, HouseNo: o.HouseNo, BuildingStreet: o.BuildingStreet,
		Landmark: o.Landmark, PinCode: o.PinCode, Location: LatLng(o.Drop), Instructions: o.Instructions}
	cat, err := s.catalog()
	if err != nil {
		return v, err
	}
	pc, err := cat.PickupContact(ctx, o.RestaurantID)
	if err != nil {
		return v, err
	}
	v.Pickup.Address, v.Pickup.Landmark = pc.AddressLine, pc.Landmark
	if v.Status == DeliveryAssigned || v.Status == DeliveryAtRestaurant {
		v.Pickup.Phone = &pc.Phone
	}
	us, err := s.users()
	if err != nil {
		return v, err
	}
	phone, err := us.ContactPhone(ctx, o.CustomerID)
	if err != nil {
		return v, err
	}
	v.Drop.ContactPhoneMasked = maskPhone(phone)
	if (v.Status == DeliveryPickedUp || v.Status == DeliveryAtDrop) && phone != "" {
		v.Drop.ContactPhone = &phone
	}
	if v.Undeliverable, err = s.riderUndeliverable(ctx, q, deliveryID); err != nil {
		return v, err
	}
	// Steps since the delivery last waited for a rider, so one who takes over does not see the
	// previous rider's; an undeliverable request keeps the status and is not a step.
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (to_status) to_status, occurred_at FROM delivery_status_history
		WHERE delivery_id = $1 AND from_status IS DISTINCT FROM to_status
		  AND seq >= coalesce((SELECT max(seq) FROM delivery_status_history WHERE delivery_id = $1 AND to_status = 'UNASSIGNED'), 0)
		ORDER BY to_status, seq DESC`, deliveryID)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Milestones = []Milestone{}
	for rows.Next() {
		var m Milestone
		if err := rows.Scan(&m.Status, &m.At); err != nil {
			return v, err
		}
		v.Milestones = append(v.Milestones, m)
	}
	if err := rows.Err(); err != nil {
		return v, err
	}
	slices.SortFunc(v.Milestones, func(a, b Milestone) int { return a.At.Compare(b.At) })
	return v, nil
}

func maskPhone(p string) string {
	if len(p) < 4 {
		return ""
	}
	return strings.Repeat("•", 6) + p[len(p)-4:]
}

// ---- Rider side ----

// ActiveDelivery is the rider's delivery in progress, or nil.
func (s *service) ActiveDelivery(ctx context.Context, userID uuid.UUID) (*RiderDelivery, error) {
	r, err := s.riderOf(ctx, s.deps.Pool, userID)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	err = s.deps.Pool.QueryRow(ctx, `SELECT id FROM deliveries WHERE rider_id = $1 AND status = ANY($2)`, r.ID, activeStatuses).Scan(&id)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v, err := s.riderView(ctx, s.deps.Pool, id)
	return &v, err
}

// RiderDeliveryGet is one of the rider's deliveries.
func (s *service) RiderDeliveryGet(ctx context.Context, userID, deliveryID uuid.UUID) (RiderDelivery, error) {
	r, err := s.riderOf(ctx, s.deps.Pool, userID)
	if err != nil {
		return RiderDelivery{}, err
	}
	var ok bool
	if err := s.deps.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE id = $1 AND rider_id = $2)`,
		deliveryID, r.ID).Scan(&ok); err != nil {
		return RiderDelivery{}, err
	}
	if !ok {
		return RiderDelivery{}, errDeliveryNotFound
	}
	return s.riderView(ctx, s.deps.Pool, deliveryID)
}

// MilestoneInput is what every rider milestone carries.
type MilestoneInput struct {
	ClientEventID   uuid.UUID    `json:"clientEventId"`
	OccurredAt      time.Time    `json:"occurredAt"`
	Location        LatLng       `json:"location"`
	ExpectedVersion *int         `json:"expectedVersion"`
	PickupPin       *string      `json:"pickupPin"`
	CODCollected    *money.Money `json:"codCollected"`
	DeliveryCode    *string      `json:"deliveryCode"`
}

// Rider milestones.
const (
	MilestoneArrivedAtRestaurant = "arrived-at-restaurant"
	MilestonePickedUp            = "picked-up"
	MilestoneArrivedAtDrop       = "arrived-at-drop"
	MilestoneDelivered           = "delivered"
)

type milestoneRule struct {
	from    []string
	to      string
	command string
}

var milestones = map[string]milestoneRule{
	MilestoneArrivedAtRestaurant: {from: []string{DeliveryAssigned}, to: DeliveryAtRestaurant, command: "ArrivedAtRestaurant"},
	MilestonePickedUp:            {from: []string{DeliveryAssigned, DeliveryAtRestaurant}, to: DeliveryPickedUp, command: "PickedUp"},
	MilestoneArrivedAtDrop:       {from: []string{DeliveryPickedUp}, to: DeliveryAtDrop, command: "ArrivedAtDrop"},
	MilestoneDelivered:           {from: []string{DeliveryPickedUp, DeliveryAtDrop}, to: DeliveryDelivered, command: "Delivered"},
}

// Milestone records one step of the rider's delivery (D-07 to D-10).
func (s *service) Milestone(ctx context.Context, userID, deliveryID uuid.UUID, step string, in MilestoneInput) (RiderDelivery, error) {
	rule, ok := milestones[step]
	if !ok {
		return RiderDelivery{}, apperr.NotFound("Not found.")
	}
	if in.ClientEventID == uuid.Nil {
		return RiderDelivery{}, fieldErr("clientEventId", "REQUIRED", "send a new id for each tap")
	}
	if !in.Location.valid() {
		return RiderDelivery{}, apperr.Validation(apperr.FieldError{Field: "location", Code: apperr.CodeInvalidLocation, Detail: "share your location"})
	}
	now := s.deps.Clock.Now()
	var clientAt *time.Time
	if !in.OccurredAt.IsZero() {
		clientAt = &in.OccurredAt
	}
	var out RiderDelivery
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := s.activeRiderOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		d, err := s.lockDelivery(ctx, tx, `id = $1 AND rider_id = $2`, deliveryID, r.ID)
		if err != nil {
			return err
		}
		var replay bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_status_history WHERE delivery_id = $1 AND command_id = $2)`,
			d.id, in.ClientEventID).Scan(&replay); err != nil {
			return err
		}
		if !replay {
			if in.ExpectedVersion != nil && *in.ExpectedVersion != d.version {
				return apperr.PreconditionFailed(d.version)
			}
			if !slices.Contains(rule.from, d.status) {
				return apperr.Conflict(apperr.CodeDeliveryInvalidTransition, "This delivery is already "+humanDelivery(d.status)+".").
					With("currentStatus", d.status)
			}
			if d.undeliverable {
				return errRequestOpen
			}
			if err := s.applyMilestone(ctx, tx, r, d, rule, in, now); err != nil {
				return err
			}
			a := actor{kind: "RIDER", userID: &userID, riderID: &r.ID}
			if err := s.history(ctx, tx, d.id, &d.status, rule.to, rule.command, a, nil, &in.ClientEventID, &in.Location, clientAt); err != nil {
				return err
			}
		}
		out, err = s.riderView(ctx, tx, d.id)
		return err
	})
	return out, err
}

func (s *service) applyMilestone(ctx context.Context, tx pgx.Tx, r Rider, d deliveryRow, rule milestoneRule, in MilestoneInput, now time.Time) error {
	ord, err := s.ordering()
	if err != nil {
		return err
	}
	switch rule.to {
	case DeliveryAtRestaurant:
		_, err = tx.Exec(ctx, `UPDATE deliveries SET status = 'AT_RESTAURANT', at_restaurant_at = $2, version = version + 1
			WHERE id = $1`, d.id, now)
	case DeliveryPickedUp:
		var skipped bool
		if skipped, err = ord.RiderPickedUp(ctx, tx, d.orderID, r.UserID, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE deliveries SET status = 'PICKED_UP', picked_up_at = $2,
			at_restaurant_at = coalesce(at_restaurant_at, $2), restaurant_skipped_ready = $3, version = version + 1
			WHERE id = $1`, d.id, now, skipped)
	case DeliveryAtDrop:
		_, err = tx.Exec(ctx, `UPDATE deliveries SET status = 'AT_DROP', at_drop_at = $2, version = version + 1
			WHERE id = $1`, d.id, now)
	case DeliveryDelivered:
		var collected *int64
		if d.cod > 0 {
			want := money.INR(money.Paise(d.cod))
			if in.CODCollected == nil || in.CODCollected.Currency != money.CurrencyINR || in.CODCollected.AmountPaise != d.cod {
				return apperr.Unprocessable(apperr.CodeCODAmountMismatch, "Collect "+money.Format(money.Paise(d.cod), true)+" in cash before you hand over.").
					With("expected", want)
			}
			collected = &d.cod
		}
		if err = ord.RiderDelivered(ctx, tx, d.orderID, r.UserID, now); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE deliveries SET status = 'DELIVERED', delivered_at = $2,
			at_drop_at = coalesce(at_drop_at, $2), cod_collected_paise = $3, version = version + 1
			WHERE id = $1`, d.id, now, collected); err != nil {
			return err
		}
		err = s.freeRider(ctx, tx, r.ID, d.cod)
	}
	return err
}

func humanDelivery(status string) string {
	switch status {
	case DeliveryAtRestaurant:
		return "at the restaurant"
	case DeliveryAtDrop:
		return "at the customer"
	default:
		return strings.ToLower(strings.ReplaceAll(status, "_", " "))
	}
}

// CashSummary is the rider's COD cash position.
type CashSummary struct {
	CashInHand money.Money `json:"cashInHand"`
	CashLimit  money.Money `json:"cashLimit"`
	CODBlocked bool        `json:"codBlocked"`
}

// Cash is the rider's cash in hand against their limit.
func (s *service) Cash(ctx context.Context, userID uuid.UUID) (CashSummary, error) {
	r, err := s.riderOf(ctx, s.deps.Pool, userID)
	if err != nil {
		return CashSummary{}, err
	}
	c := CashSummary{CashLimit: r.CashLimit, CashInHand: money.INR(0)}
	if r.Availability != nil {
		c.CashInHand, c.CODBlocked = r.Availability.CashInHand, r.Availability.CODBlocked
	}
	return c, nil
}

// ---- Admin side ----

// AdminDelivery is one delivery on the ops board.
type AdminDelivery struct {
	ID             uuid.UUID   `json:"id"`
	OrderID        uuid.UUID   `json:"orderId"`
	OrderCode      string      `json:"orderCode"`
	OrderStatus    string      `json:"orderStatus"`
	Status         string      `json:"status"`
	Version        int         `json:"version"`
	CityID         uuid.UUID   `json:"cityId"`
	RestaurantName string      `json:"restaurantName"`
	DropPinCode    string      `json:"dropPinCode"`
	DistanceM      int         `json:"distanceM"`
	COD            CODView     `json:"cod"`
	Rider          *RiderRef   `json:"rider"`
	PrepMinutes    *int        `json:"prepMinutes"`
	AcceptedAt     *time.Time  `json:"acceptedAt"`
	ReadyAt        *time.Time  `json:"readyAt"`
	AssignedAt     *time.Time  `json:"assignedAt"`
	PickedUpAt     *time.Time  `json:"pickedUpAt"`
	DeliveredAt    *time.Time  `json:"deliveredAt"`
	CreatedAt      time.Time   `json:"createdAt"`
	PickupLocation LatLng      `json:"pickupLocation"`
	Total          money.Money `json:"total"`
	// UndeliverableRequest is the rider's open request to give up, for ops to decide (D-11).
	UndeliverableRequest *AdminUndeliverableRequest `json:"undeliverableRequest"`
}

// RiderRef names a delivery's rider for ops.
type RiderRef struct {
	ID    uuid.UUID `json:"id"`
	Name  *string   `json:"name"`
	Phone *string   `json:"phone"`
}

const adminDeliverySelect = `SELECT d.id, d.order_id, o.code, o.status, d.status, d.version, d.city_id,
	coalesce(o.restaurant_snapshot->>'name', ''), coalesce(o.delivery_address_snapshot->>'pinCode', ''),
	d.est_road_distance_m, d.cod_amount_paise, d.rider_id, u.full_name, u.phone_e164, o.prep_time_min,
	o.accepted_at, o.ready_at, d.assigned_at, d.picked_up_at, d.delivered_at, d.created_at,
	ST_Y(d.pickup_location::geometry), ST_X(d.pickup_location::geometry), o.total_paise,
	d.undeliverable_requested_at, d.undeliverable_reason_code, d.undeliverable_note, d.call_attempts, d.at_drop_at
	FROM deliveries d JOIN orders o ON o.id = d.order_id
	LEFT JOIN riders r ON r.id = d.rider_id LEFT JOIN users u ON u.id = r.user_id`

func scanAdminDelivery(row scanner) (AdminDelivery, error) {
	var (
		a          AdminDelivery
		cod, total int64
		riderID    *uuid.UUID
		name, ph   *string
		reqAt      *time.Time
		reason     *string
		req        AdminUndeliverableRequest
	)
	err := row.Scan(&a.ID, &a.OrderID, &a.OrderCode, &a.OrderStatus, &a.Status, &a.Version, &a.CityID, &a.RestaurantName,
		&a.DropPinCode, &a.DistanceM, &cod, &riderID, &name, &ph, &a.PrepMinutes, &a.AcceptedAt, &a.ReadyAt,
		&a.AssignedAt, &a.PickedUpAt, &a.DeliveredAt, &a.CreatedAt, &a.PickupLocation.Lat, &a.PickupLocation.Lng, &total,
		&reqAt, &reason, &req.Note, &req.CallAttempts, &req.AtDropAt)
	if err != nil {
		return a, err
	}
	a.COD = CODView{Required: cod > 0, Amount: money.INR(money.Paise(cod))}
	a.Total = money.INR(money.Paise(total))
	if riderID != nil {
		a.Rider = &RiderRef{ID: *riderID, Name: name, Phone: ph}
	}
	if a.Status == DeliveryAtDrop && reqAt != nil && reason != nil {
		req.RequestedAt, req.ReasonCode = *reqAt, *reason
		a.UndeliverableRequest = &req
	}
	return a, nil
}

// AdminDeliveries lists deliveries in the admin's cities: by default the open ones, oldest
// first, so the order waiting longest is on top.
func (s *service) AdminDeliveries(ctx context.Context, p *auth.Principal, statuses []string) ([]AdminDelivery, error) {
	if err := opsOnly(p); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		statuses = openStatuses
	}
	for _, st := range statuses {
		if !slices.Contains(allStatuses, st) {
			return nil, fieldErr("status", "INVALID_ENUM", "must be delivery statuses")
		}
	}
	var cities []uuid.UUID
	if len(p.CityScopes) > 0 {
		cities = p.CityScopes
	}
	rows, err := s.deps.Pool.Query(ctx, adminDeliverySelect+` WHERE d.status = ANY($1) AND ($2::uuid[] IS NULL OR d.city_id = ANY($2))
		ORDER BY d.created_at LIMIT 200`, statuses, cities)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminDelivery{}
	for rows.Next() {
		a, err := scanAdminDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *service) adminDelivery(ctx context.Context, q db.Querier, id uuid.UUID) (AdminDelivery, error) {
	a, err := scanAdminDelivery(q.QueryRow(ctx, adminDeliverySelect+` WHERE d.id = $1`, id))
	if db.IsNoRows(err) {
		return a, errDeliveryNotFound
	}
	return a, err
}

// AssignInput is adminAssignDelivery's body.
type AssignInput struct {
	RiderID           uuid.UUID `json:"riderId"`
	Reason            string    `json:"reason"`
	OverrideCashLimit bool      `json:"overrideCashLimit"`
}

// Assign gives an unassigned delivery to an online rider (D-06). The rider must be active, in
// the delivery's city, online and free, and have room under their cash limit for a COD order
// unless ops override it.
func (s *service) Assign(ctx context.Context, p *auth.Principal, deliveryID uuid.UUID, in AssignInput) (AdminDelivery, error) {
	if err := opsOnly(p); err != nil {
		return AdminDelivery{}, err
	}
	reason, err := trimLen("reason", in.Reason, 3, 500)
	if err != nil {
		return AdminDelivery{}, err
	}
	now := s.deps.Clock.Now()
	var out AdminDelivery
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, err := s.lockDelivery(ctx, tx, `id = $1`, deliveryID)
		if err != nil {
			return err
		}
		if !p.InCityScope(d.cityID) {
			return errDeliveryNotFound
		}
		if d.status != DeliveryUnassigned && d.status != DeliveryOffered {
			return apperr.Conflict(apperr.CodeDeliveryInvalidTransition, "This delivery is already "+humanDelivery(d.status)+".").
				With("currentStatus", d.status)
		}
		var (
			status, state string
			cityID        uuid.UUID
			limit         *int64
			cash          int64
			blocked       bool
		)
		err = tx.QueryRow(ctx, `SELECT r.status, r.city_id, r.cash_limit_paise, a.state, a.cash_in_hand_paise, a.cod_blocked
			FROM riders r JOIN rider_availability a ON a.rider_id = r.id WHERE r.id = $1 FOR UPDATE OF a`, in.RiderID).
			Scan(&status, &cityID, &limit, &state, &cash, &blocked)
		if db.IsNoRows(err) {
			return apperr.Unprocessable(apperr.CodeRiderNotEligible, "That rider is not approved.")
		}
		if err != nil {
			return err
		}
		switch {
		case status != RiderActive:
			return apperr.Unprocessable(apperr.CodeRiderNotEligible, "That rider is "+humanStatus(status)+".")
		case cityID != d.cityID:
			return apperr.Unprocessable(apperr.CodeRiderNotEligible, "That rider works in another city.")
		case state == StateOnDelivery:
			return apperr.Conflict(apperr.CodeRiderHasActiveDelivery, "That rider is already on a delivery.")
		case state != StateAvailable:
			return apperr.Unprocessable(apperr.CodeRiderNotOnline, "That rider is offline.")
		}
		if d.cod > 0 && !in.OverrideCashLimit {
			if l := int64(cashLimit(limit)); blocked || cash+d.cod > l {
				return apperr.Unprocessable(apperr.CodeRiderCashLimitReached, "That rider would hold more cash than their limit.").
					With("cashInHand", money.INR(money.Paise(cash))).With("cashLimit", money.INR(money.Paise(l)))
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_offers SET status = 'REVOKED', close_reason = 'REVOKED_MANUAL_ASSIGN',
			responded_at = $2 WHERE delivery_id = $1 AND status = 'PENDING'`, d.id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE deliveries SET status = 'ASSIGNED', rider_id = $2, assigned_at = $3,
			version = version + 1 WHERE id = $1`, d.id, in.RiderID, now); err != nil {
			if db.IsUniqueViolation(err, "ux_deliveries__rider_active") {
				return apperr.Conflict(apperr.CodeRiderHasActiveDelivery, "That rider is already on a delivery.")
			}
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_availability SET state = 'ON_DELIVERY', active_delivery_count = 1,
			state_changed_at = $2 WHERE rider_id = $1`, in.RiderID, now); err != nil {
			return err
		}
		a := actor{kind: "ADMIN", userID: &p.UserID, riderID: &in.RiderID}
		if err := s.history(ctx, tx, d.id, &d.status, DeliveryAssigned, "ManualAssign", a, &reason, nil, nil, nil); err != nil {
			return err
		}
		changes := map[string]any{"status": map[string]string{"from": d.status, "to": DeliveryAssigned}, "riderId": in.RiderID}
		if in.OverrideCashLimit {
			changes["overrideCashLimit"] = true
		}
		if err := s.record(ctx, tx, p, d.cityID, "delivery.assign", "delivery", d.id, reason, changes); err != nil {
			return err
		}
		out, err = s.adminDelivery(ctx, tx, d.id)
		return err
	})
	return out, err
}

// Unassign takes a delivery back from its rider before pickup (D-13). The rider goes back to
// available, or offline when they cannot carry on (a breakdown or an accident), and the delivery
// waits for another rider.
func (s *service) Unassign(ctx context.Context, p *auth.Principal, deliveryID uuid.UUID, reason string, riderOffline bool) (AdminDelivery, error) {
	if err := opsOnly(p); err != nil {
		return AdminDelivery{}, err
	}
	reason, err := trimLen("reason", reason, 3, 500)
	if err != nil {
		return AdminDelivery{}, err
	}
	now := s.deps.Clock.Now()
	var out AdminDelivery
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, err := s.lockDelivery(ctx, tx, `id = $1`, deliveryID)
		if err != nil {
			return err
		}
		if !p.InCityScope(d.cityID) {
			return errDeliveryNotFound
		}
		if d.status != DeliveryAssigned && d.status != DeliveryAtRestaurant {
			msg := "This delivery is " + humanDelivery(d.status) + "."
			if d.status == DeliveryPickedUp || d.status == DeliveryAtDrop {
				msg = "The rider already has the food, so it cannot be unassigned. Cancel the order if they cannot carry on."
			}
			return apperr.Conflict(apperr.CodeDeliveryInvalidTransition, msg).With("currentStatus", d.status)
		}
		if _, err := tx.Exec(ctx, `UPDATE deliveries SET status = 'UNASSIGNED', rider_id = NULL, assigned_at = NULL,
			at_restaurant_at = NULL, dispatch_after = $2, version = version + 1 WHERE id = $1`, d.id, now); err != nil {
			return err
		}
		if err := s.freeRider(ctx, tx, *d.riderID, 0); err != nil {
			return err
		}
		if riderOffline {
			if _, err := tx.Exec(ctx, `UPDATE rider_availability SET state = 'OFFLINE', offline_reason = 'ADMIN_FORCED',
				online_since = NULL, state_changed_at = $2 WHERE rider_id = $1 AND state <> 'OFFLINE'`, *d.riderID, now); err != nil {
				return err
			}
		}
		a := actor{kind: "ADMIN", userID: &p.UserID, riderID: d.riderID}
		if err := s.history(ctx, tx, d.id, &d.status, DeliveryUnassigned, "Unassign", a, &reason, nil, nil, nil); err != nil {
			return err
		}
		changes := map[string]any{"status": map[string]string{"from": d.status, "to": DeliveryUnassigned}, "riderId": d.riderID}
		if riderOffline {
			changes["riderOffline"] = true
		}
		if err := s.record(ctx, tx, p, d.cityID, "delivery.unassign", "delivery", d.id, reason, changes); err != nil {
			return err
		}
		out, err = s.adminDelivery(ctx, tx, d.id)
		return err
	})
	return out, err
}

var _ ordering.DeliveryHooks = (*service)(nil)
