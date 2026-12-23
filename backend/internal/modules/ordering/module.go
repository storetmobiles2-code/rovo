// Package ordering owns order placement (Idempotency-Key, stale-quote 409, COD caps through the
// quote), the order state machine (doc 13), the River timers (180 s accept window, 60 s
// auto-PREPARING), status history, the customer cancellation rules and the restaurant inbox
// (charter §3).
//
// V1 launch scope (doc 34 step 2): cash on delivery only. Online payment answers 422
// FEATURE_DISABLED until the payments module lands. Delivery states (PICKED_UP onwards) are
// driven by dispatch, which calls ordering inside its own transaction.
package ordering

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/pricing"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// Service is the ordering module's public API (charter §5).
type Service interface {
	// Place creates a cash-on-delivery order from a signed quote (doc 13 O-02).
	Place(ctx context.Context, req PlaceRequest) (Order, error)
	// Get returns one of the customer's orders. Another customer's order is not found.
	Get(ctx context.Context, userID, orderID uuid.UUID) (Order, error)
	// List returns a page of the customer's orders, newest first: live ones, or past ones.
	List(ctx context.Context, userID uuid.UUID, past bool, offset, limit int) (Page[OrderSummary], error)
	// Cancel cancels the customer's order where the rules allow it (doc 13 O-09, O-11, O-13).
	Cancel(ctx context.Context, req CancelRequest) (Order, error)

	// PartnerList returns a page of an outlet's orders in one inbox view.
	PartnerList(ctx context.Context, userID, restaurantID uuid.UUID, view string, offset, limit int) (Page[PartnerOrder], error)
	// PartnerGet returns one of the outlet's orders.
	PartnerGet(ctx context.Context, userID, restaurantID, orderID uuid.UUID) (PartnerOrder, error)
	// Ack records that the outlet has seen a new order.
	Ack(ctx context.Context, userID, restaurantID, orderID uuid.UUID) error
	// Accept accepts a new order with a preparation time (doc 13 O-06).
	Accept(ctx context.Context, cmd Command, prepMinutes int) (PartnerOrder, error)
	// Reject turns a new order away (doc 13 O-07).
	Reject(ctx context.Context, cmd Command, in RejectInput) (PartnerOrder, error)
	// StartPreparing moves an accepted order to PREPARING (doc 13 O-10).
	StartPreparing(ctx context.Context, cmd Command) (PartnerOrder, error)
	// MarkReady marks an order ready for pickup (doc 13 O-12).
	MarkReady(ctx context.Context, cmd Command) (PartnerOrder, error)

	// AcceptTimeout cancels an order the outlet did not accept in time (doc 13 O-08). It is the
	// accept timer's work and a no-op once the order has moved on.
	AcceptTimeout(ctx context.Context, orderID uuid.UUID) error
	// AutoPrepare moves an accepted order to PREPARING after 60 s (doc 13 O-10). It is the
	// timer's work and a no-op once the order has moved on.
	AutoPrepare(ctx context.Context, orderID uuid.UUID) error

	// DeliveryOrder reads an order for the dispatch module through q (doc 13 §3.2 rule 2).
	DeliveryOrder(ctx context.Context, q db.Querier, orderID uuid.UUID) (DeliveryOrder, error)
	// RiderPickedUp mirrors the rider's pickup on the order inside tx (doc 13 O-14, O-15) and
	// reports whether the restaurant skipped "ready".
	RiderPickedUp(ctx context.Context, tx pgx.Tx, orderID, riderUserID uuid.UUID, now time.Time) (bool, error)
	// RiderDelivered mirrors the rider's handover on the order inside tx (doc 13 O-17).
	RiderDelivered(ctx context.Context, tx pgx.Tx, orderID, riderUserID uuid.UUID, now time.Time) error
	// Undeliverable closes an order that ops agree could not be delivered, inside tx (doc 13
	// O-18), and returns what the restaurant is owed.
	Undeliverable(ctx context.Context, tx pgx.Tx, in UndeliverableInput) (money.Money, error)

	// AdminCancel cancels an order for ops or support (doc 13 O-09, O-11, O-13, O-16, O-19).
	AdminCancel(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, in AdminCancelInput) (AdminOrderResult, error)
	// AcceptOnBehalf accepts a new order for the restaurant (doc 13 O-06).
	AcceptOnBehalf(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, prepMinutes int, reason string) (AdminOrderResult, error)
	// ReadyOnBehalf marks an order ready for the restaurant (doc 13 O-12).
	ReadyOnBehalf(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, reason string) (AdminOrderResult, error)
}

// PlaceRequest is the order-placement input (schema CreateOrderRequest).
type PlaceRequest struct {
	UserID               uuid.UUID
	QuoteID              string
	CustomerNote         string
	DeliveryInstructions string
	Locale               string
	ClientApp            string
}

// CancelRequest is a customer's cancellation (schema ReasonCodeRequest).
type CancelRequest struct {
	UserID     uuid.UUID
	OrderID    uuid.UUID
	CommandID  uuid.UUID
	ReasonCode string
	Note       string
}

// Command addresses one of an outlet's orders on behalf of a member of its staff.
type Command struct {
	UserID       uuid.UUID
	RestaurantID uuid.UUID
	OrderID      uuid.UUID
	// CommandID comes from the Idempotency-Key; a command already applied answers with the
	// order as it stands (doc 13 §7.2).
	CommandID uuid.UUID
	// Version is the If-Match version; 0 when the caller sent none.
	Version int
}

// RejectInput is schema RejectOrderRequest.
type RejectInput struct {
	ReasonCode        string
	OutOfStockItemIDs []uuid.UUID
	PauseMinutes      *int
}

// Page is a page of results; NextOffset is 0 on the last page.
type Page[T any] struct {
	Items      []T
	NextOffset int
}

// Status is an order status (doc 13).
type Status string

// Order statuses (doc 11 schema OrderStatus).
const (
	StatusPendingPayment Status = "PENDING_PAYMENT"
	StatusPlaced         Status = "PLACED"
	StatusAccepted       Status = "ACCEPTED"
	StatusPreparing      Status = "PREPARING"
	StatusReadyForPickup Status = "READY_FOR_PICKUP"
	StatusPickedUp       Status = "PICKED_UP"
	StatusDelivered      Status = "DELIVERED"
	StatusPaymentFailed  Status = "PAYMENT_FAILED"
	StatusRejected       Status = "REJECTED"
	StatusCancelled      Status = "CANCELLED"
	StatusUndeliverable  Status = "UNDELIVERABLE"
)

// Timing rules (doc 13 §5.1). The admin config registry is not built yet, so they are constants.
const (
	AcceptWindow       = 180 * time.Second // ordering.accept_window_s
	CancelGrace        = 60 * time.Second  // ordering.customer_cancel_grace_s
	AutoPreparingAfter = 60 * time.Second  // ordering.auto_preparing_s
	MissedOrderPause   = 30 * time.Minute  // ordering.missed_order_pause_s
	MinPrepMinutes     = 5
	MaxPrepMinutes     = 90
	maxBusyPause       = 120 // minutes an outlet may pause itself for when too busy
)

// CustomerCancelReasons are the customer's cancellation reasons (doc 13 §6.3, ORDER_CANCEL).
var CustomerCancelReasons = []string{
	"CUSTOMER_CHANGED_MIND", "CUSTOMER_ORDERED_BY_MISTAKE", "CUSTOMER_WRONG_ADDRESS",
	"CUSTOMER_TAKING_TOO_LONG", "CUSTOMER_OTHER",
}

// RejectReasons are the outlet's reasons for turning an order away (doc 13 §6.3, ORDER_REJECT).
var RejectReasons = []string{
	"ITEMS_OUT_OF_STOCK", "TOO_BUSY", "CLOSING_SOON", "KITCHEN_ISSUE", "RESTAURANT_OTHER",
}

// OrderSummary is schema OrderSummary.
type OrderSummary struct {
	ID            uuid.UUID     `json:"id"`
	Code          string        `json:"code"`
	Status        Status        `json:"status"`
	Restaurant    RestaurantRef `json:"restaurant"`
	Total         money.Money   `json:"total"`
	PaymentMethod string        `json:"paymentMethod"`
	CreatedAt     time.Time     `json:"createdAt"`
}

// RestaurantRef names the outlet on an order.
type RestaurantRef struct {
	ID       uuid.UUID         `json:"id"`
	Name     string            `json:"name"`
	NameI18n map[string]string `json:"nameI18n"`
}

// Order is schema Order: the customer's view of an order.
type Order struct {
	OrderSummary
	Version          int                 `json:"version"`
	PaymentStatus    string              `json:"paymentStatus"`
	Items            []pricing.QuoteLine `json:"items"`
	Bill             pricing.Bill        `json:"bill"`
	DeliveryAddress  map[string]any      `json:"deliveryAddress"`
	ETAAt            *time.Time          `json:"etaAt"`
	Timeline         []TimelineEntry     `json:"timeline"`
	Cancellable      Cancellable         `json:"cancellable"`
	CancelReasonCode *string             `json:"cancelReasonCode"`
	PlacedVia        string              `json:"placedVia"`
	CustomerNote     *string             `json:"customerNote"`
	Instructions     *string             `json:"deliveryInstructions"`
	PrepTimeMinutes  *int                `json:"prepTimeMinutes"`
}

// TimelineEntry is one status the order went through.
type TimelineEntry struct {
	Status Status    `json:"status"`
	At     time.Time `json:"at"`
}

// Cancellable tells the customer whether they may cancel now, until when, and with which reasons.
type Cancellable struct {
	Allowed     bool       `json:"allowed"`
	FreeUntil   *time.Time `json:"freeUntil"`
	ReasonCodes []string   `json:"reasonCodes"`
}

// PartnerOrder is schema PartnerOrder: the outlet's view of an order. It carries the customer's
// first name only.
type PartnerOrder struct {
	ID                uuid.UUID           `json:"id"`
	Code              string              `json:"code"`
	Status            Status              `json:"status"`
	Version           int                 `json:"version"`
	PlacedAt          time.Time           `json:"placedAt"`
	AcceptBy          *time.Time          `json:"acceptBy"`
	PrepTimeMinutes   *int                `json:"prepTimeMinutes"`
	ReadyBy           *time.Time          `json:"readyBy"`
	Items             []pricing.QuoteLine `json:"items"`
	CustomerFirstName string              `json:"customerFirstName"`
	CustomerNote      *string             `json:"customerNote"`
	PaymentMethod     string              `json:"paymentMethod"`
	Total             money.Money         `json:"total"`
	Earnings          Earnings            `json:"earnings"`
	CancelReasonCode  *string             `json:"cancelReasonCode"`
}

// Earnings is the outlet's estimated share of an order: the food value, the commission on it
// and what is left. The settlement run is the final word. For an order that ended without a
// delivery, Net is what the outlet is owed for it: nothing unless the food had been made.
type Earnings struct {
	FoodValue  money.Money `json:"foodValue"`
	Commission money.Money `json:"commission"`
	Net        money.Money `json:"net"`
}

// Event-type constants published by ordering (doc 13 §8).
const (
	EventOrderPlaced    = "ordering.order_placed.v1"
	EventOrderAccepted  = "ordering.order_accepted.v1"
	EventOrderRejected  = "ordering.order_rejected.v1"
	EventOrderPreparing = "ordering.order_preparing.v1"
	EventOrderReady     = "ordering.order_ready_for_pickup.v1"
	EventOrderCancelled = "ordering.order_cancelled.v1"
)

// AcceptLadderArgs fires when the accept window closes (T-ACC-TIMEOUT, doc 13 O-08). The ring and
// owner escalation steps come with the notifications work; Step is kept for them.
type AcceptLadderArgs struct {
	OrderID uuid.UUID `json:"orderId"`
	Step    int       `json:"step"`
}

// Kind implements queue.JobArgs.
func (AcceptLadderArgs) Kind() string { return "ordering.accept_ladder" }

// AutoPreparingArgs moves ACCEPTED → PREPARING after 60 s if the restaurant has not (doc 13 O-10).
type AutoPreparingArgs struct {
	OrderID uuid.UUID `json:"orderId"`
}

// Kind implements queue.JobArgs.
func (AutoPreparingArgs) Kind() string { return "ordering.auto_preparing" }

type service struct {
	deps      *app.Deps
	cursorKey []byte
}

// New constructs the ordering module.
func New(deps *app.Deps) *app.Module {
	s := &service{deps: deps}
	if deps.Config != nil {
		s.cursorKey = deps.Config.DeriveKey("ordering/cursor")
	}
	return &app.Module{Name: app.ServiceOrdering, Service: Service(s), Routes: s.registerRoutes, Jobs: s.registerJobs}
}

type acceptLadderWorker struct {
	queue.WorkerDefaults[AcceptLadderArgs]
	s *service
}

func (w *acceptLadderWorker) Work(ctx context.Context, j *queue.Job[AcceptLadderArgs]) error {
	return w.s.AcceptTimeout(ctx, j.Args.OrderID)
}

type autoPreparingWorker struct {
	queue.WorkerDefaults[AutoPreparingArgs]
	s *service
}

func (w *autoPreparingWorker) Work(ctx context.Context, j *queue.Job[AutoPreparingArgs]) error {
	return w.s.AutoPrepare(ctx, j.Args.OrderID)
}

func (s *service) registerJobs(reg *queue.Registry, _ *app.Deps) {
	queue.AddWorker(reg, &acceptLadderWorker{s: s})
	queue.AddWorker(reg, &autoPreparingWorker{s: s})
}
