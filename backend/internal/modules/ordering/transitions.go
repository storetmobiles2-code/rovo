package ordering

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/events"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// actor is who caused a transition.
type actor struct {
	kind string // CUSTOMER | RESTAURANT | RIDER | ADMIN | SYSTEM
	id   *uuid.UUID
	role string
}

var systemActor = actor{kind: "SYSTEM"}

// change is one state transition. sets are extra columns written with the status (column → value).
type change struct {
	to        Status
	command   string
	actor     actor
	reason    string
	note      string // reason_text on the history row
	commandID uuid.UUID
	meta      map[string]any // metadata on the history row
	sets      [][2]any
}

// apply writes a transition in tx: the status with a version bump (CAS on the version read
// under the row lock), the history row, and returns the updated row (doc 13 §7.1).
func (s *service) apply(ctx context.Context, tx pgx.Tx, r orderRow, c change, now time.Time) (orderRow, error) {
	sql := strings.Builder{}
	sql.WriteString(`UPDATE orders SET status = $1, version = version + 1, updated_at = $2`)
	args := []any{string(c.to), now}
	for _, kv := range c.sets {
		args = append(args, kv[1])
		sql.WriteString(", " + kv[0].(string) + " = $" + strconv.Itoa(len(args)))
	}
	args = append(args, r.ID, string(r.Status), r.Version)
	n := len(args)
	sql.WriteString(" WHERE id = $" + strconv.Itoa(n-2) + " AND status = $" + strconv.Itoa(n-1) +
		" AND version = $" + strconv.Itoa(n))
	tag, err := tx.Exec(ctx, sql.String(), args...)
	if err != nil {
		return r, err
	}
	if tag.RowsAffected() != 1 {
		return r, apperr.Conflict(apperr.CodeOrderStateConflict, "The order changed. Please refresh.")
	}
	if err := s.history(ctx, tx, r, r.Status, c, now); err != nil {
		return r, err
	}
	return loadOrder(ctx, tx, r.ID, false)
}

// history appends c to the order's status history. from is empty when the order is created.
func (s *service) history(ctx context.Context, tx pgx.Tx, r orderRow, from Status, c change, now time.Time) error {
	var cmd *uuid.UUID
	if c.commandID != uuid.Nil {
		cmd = &c.commandID
	}
	meta := c.meta
	if meta == nil {
		meta = map[string]any{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO order_status_history (id, order_id, seq, from_status, to_status, command,
		  actor_type, actor_user_id, actor_role, reason_code, reason_text, command_id, metadata, occurred_at)
		VALUES ($1, $2, (SELECT COALESCE(MAX(seq), 0) + 1 FROM order_status_history WHERE order_id = $2),
		        NULLIF($3, ''), $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), $11, $12, $13)`,
		s.deps.IDs.NewID(), r.ID, string(from), string(c.to), c.command, c.actor.kind, c.actor.id, c.actor.role,
		c.reason, c.note, cmd, meta, now)
	return err
}

// applied reports whether a command with this id already changed the order (doc 13 §7.2).
func applied(ctx context.Context, q db.Querier, orderID, commandID uuid.UUID) (bool, error) {
	if commandID == uuid.Nil {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_status_history WHERE order_id = $1 AND command_id = $2)`,
		orderID, commandID).Scan(&ok)
	return ok, err
}

// publish emits the domain event and the realtime hints for a transition, inside tx.
func (s *service) publish(ctx context.Context, tx pgx.Tx, r orderRow, eventType, name string, a actor,
	payload map[string]any, inboxType string) error {
	if s.deps.Events == nil {
		return nil
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	env := events.Envelope{
		ID: s.deps.IDs.NewID(), Type: eventType, Name: name, Version: 1, OccurredAt: s.deps.Clock.Now(),
		CityID: r.CityID, AggregateType: "order", AggregateID: r.ID, AggregateVersion: r.Version,
		Actor: events.Actor{Type: a.kind, ID: a.id, Role: a.role},
	}
	if err := s.deps.Events.Publish(ctx, tx, env, body); err != nil {
		return err
	}
	hint := map[string]any{"type": "order.status", "id": r.ID, "v": r.Version, "status": r.Status}
	if err := s.deps.Events.PublishRealtime(ctx, tx, "order:"+r.ID.String(), hint); err != nil {
		return err
	}
	if inboxType != "" {
		return s.deps.Events.PublishRealtime(ctx, tx, "inbox:"+r.RestaurantID.String(),
			map[string]any{"type": inboxType, "id": r.ID, "v": r.Version})
	}
	return nil
}

func (s *service) timerOpts(at time.Time) queue.InsertOpts {
	return queue.InsertOpts{Queue: queue.QueueDefault, ScheduledAt: at, UniqueByArgs: true, UniquePeriod: 24 * time.Hour}
}

// DeliveryHooks is the part of the dispatch module that ordering calls inside a transition's
// transaction: create the delivery when an order is accepted (doc 13 D-01) and cancel it when the
// order is cancelled (D-15). Like the catalog hooks, these are direct calls in one transaction;
// they move to domain events when automatic dispatch lands.
type DeliveryHooks interface {
	OrderAccepted(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
	OrderClosed(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
	// LockDelivery takes the row lock on the order's delivery, if it has one. A cancel calls it
	// before it locks the order: a rider's milestone locks the delivery first and the order second,
	// so taking them in the same order keeps the two from deadlocking (doc 13 §7.1).
	LockDelivery(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
}

func (s *service) deliveries() (DeliveryHooks, error) {
	h, ok := s.deps.Service(app.ServiceDispatch).(DeliveryHooks)
	if !ok {
		return nil, fmt.Errorf("ordering: dispatch service not wired")
	}
	return h, nil
}

func (s *service) catalog() (catalog.Service, error) {
	cat, ok := s.deps.Service(app.ServiceCatalog).(catalog.Service)
	if !ok {
		return nil, fmt.Errorf("ordering: catalog service not wired")
	}
	return cat, nil
}

// ---- customer ----

func (s *service) Get(ctx context.Context, userID, orderID uuid.UUID) (Order, error) {
	r, err := loadOrder(ctx, s.deps.Pool, orderID, false)
	if err != nil {
		return Order{}, err
	}
	if r.CustomerID != userID {
		return Order{}, errOrderNotFound
	}
	return s.customerView(ctx, s.deps.Pool, r, "")
}

// getLocalized is Get with bill labels in the caller's language.
func (s *service) getLocalized(ctx context.Context, userID, orderID uuid.UUID, locale string) (Order, error) {
	r, err := loadOrder(ctx, s.deps.Pool, orderID, false)
	if err != nil {
		return Order{}, err
	}
	if r.CustomerID != userID {
		return Order{}, errOrderNotFound
	}
	return s.customerView(ctx, s.deps.Pool, r, locale)
}

func (s *service) List(ctx context.Context, userID uuid.UUID, past bool, offset, limit int) (Page[OrderSummary], error) {
	live := []Status{StatusPendingPayment, StatusPlaced, StatusAccepted, StatusPreparing, StatusReadyForPickup, StatusPickedUp}
	op := "IN"
	if past {
		op = "NOT IN"
	}
	rows, err := queryOrders(ctx, s.deps.Pool, `SELECT `+orderCols+` FROM orders
		 WHERE customer_id = $1 AND status `+op+` (`+statusList(live)+`)
		 ORDER BY created_at DESC, id DESC OFFSET $2 LIMIT $3`, userID, offset, limit+1)
	if err != nil {
		return Page[OrderSummary]{}, err
	}
	p := Page[OrderSummary]{Items: []OrderSummary{}}
	for i, r := range rows {
		if i == limit {
			p.NextOffset = offset + limit
			break
		}
		p.Items = append(p.Items, r.summary())
	}
	return p, nil
}

// Cancel applies the customer's cancellation (doc 13 §6.1): always free while the outlet has not
// accepted, and within 60 s of placement once it has.
func (s *service) Cancel(ctx context.Context, req CancelRequest) (Order, error) {
	if !slices.Contains(CustomerCancelReasons, req.ReasonCode) {
		return Order{}, apperr.Unprocessable(apperr.CodeReasonCodeInvalid, "Choose a reason from the list.").
			With("reasonCodes", CustomerCancelReasons)
	}
	hooks, err := s.deliveries()
	if err != nil {
		return Order{}, err
	}
	var r orderRow
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		if err = hooks.LockDelivery(ctx, tx, req.OrderID); err != nil {
			return err
		}
		if r, err = loadOrder(ctx, tx, req.OrderID, true); err != nil {
			return err
		}
		if r.CustomerID != req.UserID {
			return errOrderNotFound
		}
		if done, err := applied(ctx, tx, r.ID, req.CommandID); err != nil || done {
			return err
		}
		now := s.deps.Clock.Now()
		switch r.Status {
		case StatusPlaced:
		case StatusAccepted, StatusPreparing:
			if r.PlacedAt == nil || !now.Before(r.PlacedAt.Add(CancelGrace)) {
				return apperr.Conflict(apperr.CodeCancelGraceExpired,
					"The restaurant has started on your order, so it can no longer be cancelled here. Please contact support.")
			}
		default:
			return apperr.Conflict(apperr.CodeOrderNotCancellable, "This order can no longer be cancelled.")
		}
		a := actor{kind: "CUSTOMER", id: &req.UserID, role: "CUSTOMER"}
		from := r.Status
		sets := [][2]any{{"cancelled_by_role", "CUSTOMER"}, {"cancelled_by_user_id", req.UserID},
			{"cancel_reason_code", req.ReasonCode}, {"fault_party", "CUSTOMER"}, {"closed_at", now},
			{"payment_status", "UNPAID"}}
		if note := strings.TrimSpace(req.Note); note != "" {
			sets = append(sets, [2]any{"cancel_reason_text", note})
		}
		if r, err = s.apply(ctx, tx, r, change{to: StatusCancelled, command: "Cancel", actor: a,
			reason: req.ReasonCode, commandID: req.CommandID, sets: sets}, now); err != nil {
			return err
		}
		if from != StatusPlaced {
			// SM: D-15 — an accepted order has a delivery; cancel it and free its rider.
			if err := hooks.OrderClosed(ctx, tx, r.ID); err != nil {
				return err
			}
		}
		return s.publish(ctx, tx, r, EventOrderCancelled, "OrderCancelled", a, map[string]any{
			"orderId": r.ID, "fromStatus": from, "cancelledByRole": "CUSTOMER", "reasonCode": req.ReasonCode,
			"faultParty": "CUSTOMER", "refundPolicy": "NONE",
		}, "order.cancelled")
	})
	if err != nil {
		return Order{}, err
	}
	if r, err = loadOrder(ctx, s.deps.Pool, req.OrderID, false); err != nil {
		return Order{}, err
	}
	return s.customerView(ctx, s.deps.Pool, r, "")
}

// ---- restaurant ----

func (s *service) access(ctx context.Context, userID, restaurantID uuid.UUID) error {
	cat, err := s.catalog()
	if err != nil {
		return err
	}
	return cat.OrderAccess(ctx, userID, restaurantID)
}

func (s *service) PartnerList(ctx context.Context, userID, restaurantID uuid.UUID, view string, offset, limit int) (Page[PartnerOrder], error) {
	if err := s.access(ctx, userID, restaurantID); err != nil {
		return Page[PartnerOrder]{}, err
	}
	if view == "" {
		view = "NEW"
	}
	statuses, ok := partnerViewStatuses[view]
	if !ok {
		return Page[PartnerOrder]{}, apperr.Validation(apperr.FieldError{Field: "view", Code: "INVALID_ENUM",
			Detail: "must be NEW, PREPARING, READY, OUT or HISTORY"})
	}
	// Live tabs show the oldest first, so the next order to act on is on top; history is newest first.
	order := "placed_at ASC, id ASC"
	if view == "HISTORY" {
		order = "placed_at DESC, id DESC"
	}
	rows, err := queryOrders(ctx, s.deps.Pool, `SELECT `+orderCols+` FROM orders
		 WHERE restaurant_id = $1 AND status IN (`+statusList(statuses)+`) AND placed_at IS NOT NULL
		 ORDER BY `+order+` OFFSET $2 LIMIT $3`, restaurantID, offset, limit+1)
	if err != nil {
		return Page[PartnerOrder]{}, err
	}
	p := Page[PartnerOrder]{}
	if len(rows) > limit {
		rows, p.NextOffset = rows[:limit], offset+limit
	}
	if p.Items, err = partnerViews(ctx, s.deps.Pool, rows); err != nil {
		return Page[PartnerOrder]{}, err
	}
	return p, nil
}

func (s *service) PartnerGet(ctx context.Context, userID, restaurantID, orderID uuid.UUID) (PartnerOrder, error) {
	if err := s.access(ctx, userID, restaurantID); err != nil {
		return PartnerOrder{}, err
	}
	return s.partnerOrder(ctx, restaurantID, orderID)
}

func (s *service) partnerOrder(ctx context.Context, restaurantID, orderID uuid.UUID) (PartnerOrder, error) {
	r, err := loadOrder(ctx, s.deps.Pool, orderID, false)
	if err != nil {
		return PartnerOrder{}, err
	}
	if r.RestaurantID != restaurantID || r.PlacedAt == nil {
		return PartnerOrder{}, errOrderNotFound
	}
	v, err := partnerViews(ctx, s.deps.Pool, []orderRow{r})
	if err != nil {
		return PartnerOrder{}, err
	}
	return v[0], nil
}

// Ack confirms the outlet has seen the order. The ring and escalation ladder that it silences
// comes with restaurant alerts (doc 34 step 4); until then it only checks access.
func (s *service) Ack(ctx context.Context, userID, restaurantID, orderID uuid.UUID) error {
	_, err := s.PartnerGet(ctx, userID, restaurantID, orderID)
	return err
}

// partnerCommand runs an outlet's command on one of its orders under the row lock. fn returns
// the changed row; a command already applied returns the order as it stands.
func (s *service) partnerCommand(ctx context.Context, cmd Command,
	fn func(tx pgx.Tx, r orderRow, a actor, now time.Time) (orderRow, error)) (PartnerOrder, error) {
	if err := s.access(ctx, cmd.UserID, cmd.RestaurantID); err != nil {
		return PartnerOrder{}, err
	}
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := loadOrder(ctx, tx, cmd.OrderID, true)
		if err != nil {
			return err
		}
		if r.RestaurantID != cmd.RestaurantID || r.PlacedAt == nil {
			return errOrderNotFound
		}
		if done, err := applied(ctx, tx, r.ID, cmd.CommandID); err != nil || done {
			return err
		}
		if cmd.Version != 0 && cmd.Version != r.Version {
			return apperr.PreconditionFailed(r.Version)
		}
		a := actor{kind: "RESTAURANT", id: &cmd.UserID, role: "RESTAURANT_STAFF"}
		_, err = fn(tx, r, a, s.deps.Clock.Now())
		return err
	})
	if err != nil {
		return PartnerOrder{}, err
	}
	return s.partnerOrder(ctx, cmd.RestaurantID, cmd.OrderID)
}

func invalidTransition(from Status, what string) error {
	return apperr.Conflict(apperr.CodeOrderInvalidTransition, "This order is "+humanStatus(from)+", so it cannot be "+what+".").
		With("status", from)
}

func humanStatus(s Status) string {
	return strings.ToLower(strings.ReplaceAll(string(s), "_", " "))
}

func (s *service) Accept(ctx context.Context, cmd Command, prep int) (PartnerOrder, error) {
	if prep < MinPrepMinutes || prep > MaxPrepMinutes {
		return PartnerOrder{}, apperr.Validation(apperr.FieldError{Field: "prepTimeMinutes", Code: "OUT_OF_RANGE",
			Detail: "must be 5 to 90 minutes"})
	}
	return s.partnerCommand(ctx, cmd, func(tx pgx.Tx, r orderRow, a actor, now time.Time) (orderRow, error) {
		return s.accept(ctx, tx, r, prep, change{actor: a, commandID: cmd.CommandID}, now)
	})
}

// accept moves a new order to ACCEPTED (SM: O-06). c carries who did it and why.
func (s *service) accept(ctx context.Context, tx pgx.Tx, r orderRow, prep int, c change, now time.Time) (orderRow, error) {
	if r.Status != StatusPlaced {
		return r, invalidTransition(r.Status, "accepted")
	}
	if !now.Before(r.PlacedAt.Add(AcceptWindow)) {
		return r, apperr.Conflict(apperr.CodeAcceptWindowClosed, "The time to accept this order has passed.")
	}
	eta := now.Add(time.Duration(prep)*time.Minute + travelAllowance)
	if r.ETAAt != nil && r.ETAAt.After(eta) {
		eta = *r.ETAAt
	}
	c.to, c.command = StatusAccepted, "Accept"
	c.sets = [][2]any{{"accepted_at", now}, {"prep_time_min", prep}, {"eta_at", eta}}
	r, err := s.apply(ctx, tx, r, c, now)
	if err != nil {
		return r, err
	}
	cat, err := s.catalog()
	if err != nil {
		return r, err
	}
	if err := cat.OrderAccepted(ctx, tx, r.RestaurantID); err != nil {
		return r, err
	}
	// SM: D-01 — the delivery is created when the order is accepted.
	hooks, err := s.deliveries()
	if err != nil {
		return r, err
	}
	if err := hooks.OrderAccepted(ctx, tx, r.ID); err != nil {
		return r, err
	}
	if err := s.deps.Queue.EnqueueTx(ctx, tx, AutoPreparingArgs{OrderID: r.ID}, s.timerOpts(now.Add(AutoPreparingAfter))); err != nil {
		return r, err
	}
	return r, s.publish(ctx, tx, r, EventOrderAccepted, "OrderAccepted", c.actor, map[string]any{
		"orderId": r.ID, "restaurantId": r.RestaurantID, "prepTimeMin": prep, "acceptedAt": now, "etaAt": eta,
	}, "")
}

// travelAllowance is the pickup-to-door time added to the preparation time for the ETA until
// dispatch computes it from the route (doc 16 §5).
const travelAllowance = 15 * time.Minute

func (s *service) Reject(ctx context.Context, cmd Command, in RejectInput) (PartnerOrder, error) {
	if !slices.Contains(RejectReasons, in.ReasonCode) {
		return PartnerOrder{}, apperr.Unprocessable(apperr.CodeReasonCodeInvalid, "Choose a reason from the list.").
			With("reasonCodes", RejectReasons)
	}
	if in.ReasonCode == "ITEMS_OUT_OF_STOCK" && len(in.OutOfStockItemIDs) == 0 {
		return PartnerOrder{}, apperr.Validation(apperr.FieldError{Field: "outOfStockItemIds", Code: "REQUIRED",
			Detail: "list the items that ran out"})
	}
	if in.PauseMinutes != nil && (*in.PauseMinutes < 1 || *in.PauseMinutes > maxBusyPause) {
		return PartnerOrder{}, apperr.Validation(apperr.FieldError{Field: "pauseMinutes", Code: "OUT_OF_RANGE",
			Detail: "must be 1 to 120 minutes"})
	}
	return s.partnerCommand(ctx, cmd, func(tx pgx.Tx, r orderRow, a actor, now time.Time) (orderRow, error) {
		if r.Status != StatusPlaced {
			return r, invalidTransition(r.Status, "rejected")
		}
		if !now.Before(r.PlacedAt.Add(AcceptWindow)) {
			return r, apperr.Conflict(apperr.CodeAcceptWindowClosed, "The time to respond to this order has passed.")
		}
		r, err := s.apply(ctx, tx, r, change{to: StatusRejected, command: "Reject", actor: a, reason: in.ReasonCode,
			commandID: cmd.CommandID, sets: [][2]any{{"cancelled_by_role", "RESTAURANT"},
				{"cancelled_by_user_id", cmd.UserID}, {"cancel_reason_code", in.ReasonCode},
				{"fault_party", "RESTAURANT"}, {"closed_at", now}, {"payment_status", "UNPAID"}}}, now)
		if err != nil {
			return r, err
		}
		cat, err := s.catalog()
		if err != nil {
			return r, err
		}
		switch {
		case in.ReasonCode == "ITEMS_OUT_OF_STOCK":
			if err := cat.ItemsOutOfStock(ctx, tx, r.RestaurantID, in.OutOfStockItemIDs); err != nil {
				return r, err
			}
		case in.ReasonCode == "TOO_BUSY" && in.PauseMinutes != nil:
			if err := cat.BusyPause(ctx, tx, r.RestaurantID, cmd.UserID, time.Duration(*in.PauseMinutes)*time.Minute); err != nil {
				return r, err
			}
		}
		return r, s.publish(ctx, tx, r, EventOrderRejected, "OrderRejected", a, map[string]any{
			"orderId": r.ID, "reasonCode": in.ReasonCode, "paymentStatus": r.PaymentStatus, "refundExpected": false,
		}, "")
	})
}

func (s *service) StartPreparing(ctx context.Context, cmd Command) (PartnerOrder, error) {
	return s.partnerCommand(ctx, cmd, func(tx pgx.Tx, r orderRow, a actor, now time.Time) (orderRow, error) {
		if r.Status == StatusPreparing {
			return r, nil // already moved by the 60 s timer: nothing to do
		}
		if r.Status != StatusAccepted {
			return r, invalidTransition(r.Status, "started")
		}
		return s.prepare(ctx, tx, r, a, cmd.CommandID, now, false)
	})
}

func (s *service) prepare(ctx context.Context, tx pgx.Tx, r orderRow, a actor, commandID uuid.UUID, now time.Time,
	auto bool) (orderRow, error) {
	r, err := s.apply(ctx, tx, r, change{to: StatusPreparing, command: "StartPreparing", actor: a,
		commandID: commandID, sets: [][2]any{{"preparing_at", now}}}, now)
	if err != nil {
		return r, err
	}
	return r, s.publish(ctx, tx, r, EventOrderPreparing, "OrderPreparing", a,
		map[string]any{"orderId": r.ID, "preparingAt": now, "auto": auto}, "")
}

func (s *service) MarkReady(ctx context.Context, cmd Command) (PartnerOrder, error) {
	return s.partnerCommand(ctx, cmd, func(tx pgx.Tx, r orderRow, a actor, now time.Time) (orderRow, error) {
		return s.markReady(ctx, tx, r, change{actor: a, commandID: cmd.CommandID}, now)
	})
}

// markReady moves an order to READY_FOR_PICKUP (SM: O-12). c carries who did it and why.
func (s *service) markReady(ctx context.Context, tx pgx.Tx, r orderRow, c change, now time.Time) (orderRow, error) {
	implicit := false
	switch r.Status {
	case StatusPreparing:
	case StatusAccepted:
		// SM: O-12 from ACCEPTED writes the implicit PREPARING row first.
		var err error
		if r, err = s.prepare(ctx, tx, r, c.actor, uuid.Nil, now, false); err != nil {
			return r, err
		}
		implicit = true
	default:
		return r, invalidTransition(r.Status, "marked ready")
	}
	c.to, c.command, c.sets = StatusReadyForPickup, "MarkReady", [][2]any{{"ready_at", now}}
	r, err := s.apply(ctx, tx, r, c, now)
	if err != nil {
		return r, err
	}
	return r, s.publish(ctx, tx, r, EventOrderReady, "OrderReadyForPickup", c.actor,
		map[string]any{"orderId": r.ID, "readyAt": now, "implicit": implicit}, "")
}

// ---- timers ----

// AcceptTimeout runs when the accept window closes (SM: O-08).
func (s *service) AcceptTimeout(ctx context.Context, orderID uuid.UUID) error {
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := loadOrder(ctx, tx, orderID, true)
		if err != nil {
			return err
		}
		now := s.deps.Clock.Now()
		if r.Status != StatusPlaced || r.PlacedAt == nil || now.Before(r.PlacedAt.Add(AcceptWindow)) {
			return nil
		}
		const reason = "RESTAURANT_UNRESPONSIVE"
		if r, err = s.apply(ctx, tx, r, change{to: StatusCancelled, command: "AcceptTimeout", actor: systemActor,
			reason: reason, sets: [][2]any{{"cancelled_by_role", "SYSTEM"}, {"cancel_reason_code", reason},
				{"fault_party", "RESTAURANT"}, {"closed_at", now}, {"payment_status", "UNPAID"}}}, now); err != nil {
			return err
		}
		cat, err := s.catalog()
		if err != nil {
			return err
		}
		if err := cat.MissedOrder(ctx, tx, r.RestaurantID, MissedOrderPause); err != nil {
			return err
		}
		return s.publish(ctx, tx, r, EventOrderCancelled, "OrderCancelled", systemActor, map[string]any{
			"orderId": r.ID, "fromStatus": StatusPlaced, "cancelledByRole": "SYSTEM", "reasonCode": reason,
			"faultParty": "RESTAURANT", "refundPolicy": "NONE",
		}, "order.cancelled")
	})
}

// AutoPrepare runs 60 s after acceptance (SM: O-10).
func (s *service) AutoPrepare(ctx context.Context, orderID uuid.UUID) error {
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := loadOrder(ctx, tx, orderID, true)
		if err != nil {
			return err
		}
		now := s.deps.Clock.Now()
		if r.Status != StatusAccepted || r.AcceptedAt == nil || now.Before(r.AcceptedAt.Add(AutoPreparingAfter)) {
			return nil
		}
		_, err = s.prepare(ctx, tx, r, systemActor, uuid.Nil, now, true)
		return err
	})
}
