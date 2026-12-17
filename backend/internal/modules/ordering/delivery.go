package ordering

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// The functions in this file are ordering's side of the delivery (doc 13 §3.2): a read port the
// dispatch module uses to build a delivery and the rider's screens, and the two order transitions
// a rider's milestones drive (O-14/O-15 picked up, O-17 delivered). Dispatch calls them inside its
// own transaction, so a delivery milestone and the order mirror commit together.

// Event types published for rider milestones (doc 13 §8).
const (
	EventOrderPickedUp  = "ordering.order_picked_up.v1"
	EventOrderDelivered = "ordering.order_delivered.v1"
)

// DeliveryOrder is what dispatch reads about an order (doc 13 §3.2 rule 2).
type DeliveryOrder struct {
	ID            uuid.UUID
	Code          string
	Status        Status
	CityID        uuid.UUID
	ZoneID        uuid.UUID
	RestaurantID  uuid.UUID
	CustomerID    uuid.UUID
	PaymentMethod string
	Total         money.Money
	ItemCount     int
	PrepMinutes   *int
	AcceptedAt    *time.Time
	ReadyAt       *time.Time
	RoadDistanceM int

	RestaurantName string
	Pickup         LatLng

	CustomerFirstName string
	HouseNo           string
	BuildingStreet    *string
	Landmark          string
	PinCode           string
	Drop              LatLng
	Instructions      *string
}

// LatLng is a WGS84 point.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// DeliveryOrder reads one order for dispatch through q (the caller's transaction or the pool).
func (s *service) DeliveryOrder(ctx context.Context, q db.Querier, orderID uuid.UUID) (DeliveryOrder, error) {
	var (
		d              DeliveryOrder
		restSnap, addr []byte
		total          int64
	)
	err := q.QueryRow(ctx, `SELECT o.id, o.code, o.status, o.city_id, o.zone_id, o.restaurant_id, o.customer_id,
		       o.payment_method, o.total_paise, o.prep_time_min, o.accepted_at, o.ready_at, o.est_road_distance_m,
		       o.restaurant_snapshot, o.delivery_address_snapshot, o.delivery_instructions,
		       ST_Y(o.pickup_location::geometry), ST_X(o.pickup_location::geometry),
		       ST_Y(o.drop_location::geometry), ST_X(o.drop_location::geometry),
		       (SELECT COALESCE(SUM(quantity), 0)::int FROM order_items WHERE order_id = o.id)
		  FROM orders o WHERE o.id = $1`, orderID).
		Scan(&d.ID, &d.Code, &d.Status, &d.CityID, &d.ZoneID, &d.RestaurantID, &d.CustomerID, &d.PaymentMethod,
			&total, &d.PrepMinutes, &d.AcceptedAt, &d.ReadyAt, &d.RoadDistanceM, &restSnap, &addr, &d.Instructions,
			&d.Pickup.Lat, &d.Pickup.Lng, &d.Drop.Lat, &d.Drop.Lng, &d.ItemCount)
	if db.IsNoRows(err) {
		return d, errOrderNotFound
	}
	if err != nil {
		return d, err
	}
	d.Total = money.INR(money.Paise(total))
	var rs struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(restSnap, &rs); err != nil {
		return d, err
	}
	d.RestaurantName = rs.Name
	var as struct {
		HouseNo           string  `json:"houseNo"`
		BuildingStreet    string  `json:"buildingStreet"`
		Landmark          string  `json:"landmark"`
		PinCode           string  `json:"pinCode"`
		CustomerFirstName string  `json:"customerFirstName"`
		Locality          *string `json:"locality"`
	}
	if err := json.Unmarshal(addr, &as); err != nil {
		return d, err
	}
	d.HouseNo, d.Landmark, d.PinCode, d.CustomerFirstName = as.HouseNo, as.Landmark, as.PinCode, as.CustomerFirstName
	if as.BuildingStreet != "" {
		d.BuildingStreet = &as.BuildingStreet
	}
	return d, nil
}

// RiderPickedUp mirrors the rider's "Picked up" on the order (SM: O-14, O-15). From PREPARING it
// writes the implicit READY_FOR_PICKUP row first. It reports whether the restaurant skipped
// "ready".
func (s *service) RiderPickedUp(ctx context.Context, tx pgx.Tx, orderID, riderUserID uuid.UUID, now time.Time) (bool, error) {
	r, err := loadOrder(ctx, tx, orderID, true)
	if err != nil {
		return false, err
	}
	a := actor{kind: "RIDER", id: &riderUserID, role: "RIDER"}
	skipped := false
	switch r.Status {
	case StatusReadyForPickup:
	case StatusPreparing:
		if r, err = s.apply(ctx, tx, r, change{to: StatusReadyForPickup, command: "RiderPickedUp", actor: a,
			sets: [][2]any{{"ready_at", now}}}, now); err != nil {
			return false, err
		}
		skipped = true
	case StatusAccepted:
		return false, apperr.Conflict(apperr.CodeOrderInvalidTransition,
			"The restaurant has not started this order yet. Wait for the food.").With("status", r.Status)
	default:
		return false, invalidTransition(r.Status, "picked up")
	}
	if r, err = s.apply(ctx, tx, r, change{to: StatusPickedUp, command: "RiderPickedUp", actor: a,
		sets: [][2]any{{"picked_up_at", now}}}, now); err != nil {
		return false, err
	}
	return skipped, s.publish(ctx, tx, r, EventOrderPickedUp, "OrderPickedUp", a,
		map[string]any{"orderId": r.ID, "pickedUpAt": now, "restaurantSkippedReady": skipped}, "order.picked_up")
}

// RiderDelivered mirrors the rider's handover on the order (SM: O-17). A cash order is marked
// COD_COLLECTED; dispatch has already checked the amount.
func (s *service) RiderDelivered(ctx context.Context, tx pgx.Tx, orderID, riderUserID uuid.UUID, now time.Time) error {
	r, err := loadOrder(ctx, tx, orderID, true)
	if err != nil {
		return err
	}
	if r.Status != StatusPickedUp {
		return invalidTransition(r.Status, "delivered")
	}
	a := actor{kind: "RIDER", id: &riderUserID, role: "RIDER"}
	sets := [][2]any{{"delivered_at", now}, {"closed_at", now}}
	if r.PaymentMethod == "COD" {
		sets = append(sets, [2]any{"payment_status", "COD_COLLECTED"})
	}
	if r, err = s.apply(ctx, tx, r, change{to: StatusDelivered, command: "RiderDelivered", actor: a, sets: sets}, now); err != nil {
		return err
	}
	return s.publish(ctx, tx, r, EventOrderDelivered, "OrderDelivered", a,
		map[string]any{"orderId": r.ID, "deliveredAt": now, "paymentStatus": r.PaymentStatus}, "order.delivered")
}
