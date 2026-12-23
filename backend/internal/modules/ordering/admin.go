package ordering

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Ops commands on an order (doc 13 §1.2, §6): cancel with a reason and a fault party, and accept
// or mark ready on the restaurant's behalf when it cannot reach its app. Every one is written to
// the audit log in the same transaction as the change.

// EventOrderUndeliverable is published when ops confirm that a delivery failed (doc 13 O-18).
const EventOrderUndeliverable = "ordering.order_undeliverable.v1"

// Fault parties (doc 13 §6.2).
const (
	FaultCustomer   = "CUSTOMER"
	FaultRestaurant = "RESTAURANT"
	FaultRider      = "RIDER"
	FaultPlatform   = "PLATFORM"
	FaultNone       = "NONE"
)

// FaultParties lists every fault party.
var FaultParties = []string{FaultCustomer, FaultRestaurant, FaultRider, FaultPlatform, FaultNone}

var (
	// cancelRoles may cancel an order before pickup; afterPickupRoles after it (doc 13 §6.1).
	cancelRoles      = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminSupport}
	afterPickupRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps}
	onBehalfRoles    = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps}
)

const maxNote = 500

// AdminCancelInput is adminCancelOrder's body.
type AdminCancelInput struct {
	ReasonCode   string       `json:"reasonCode"`
	FaultParty   string       `json:"faultParty"`
	RefundPolicy string       `json:"refundPolicy"`
	RefundAmount *money.Money `json:"refundAmount"`
	// RestaurantCompensation pays the restaurant for food it already made. Leave it out to follow
	// the rules for the fault party (doc 13 §6.2); false withholds it.
	RestaurantCompensation *bool   `json:"restaurantCompensation"`
	Note                   *string `json:"note"`
}

// AdminOrderResult is what an ops command answers: where the order stands now. It carries no
// customer details.
type AdminOrderResult struct {
	ID               uuid.UUID `json:"id"`
	Code             string    `json:"code"`
	Status           Status    `json:"status"`
	Version          int       `json:"version"`
	CancelReasonCode *string   `json:"cancelReasonCode"`
	FaultParty       *string   `json:"faultParty"`
	// RestaurantOwed is what the restaurant gets for an order that ended without a delivery.
	RestaurantOwed *money.Money `json:"restaurantOwed"`
}

func (r orderRow) adminResult() AdminOrderResult {
	out := AdminOrderResult{ID: r.ID, Code: r.Code, Status: r.Status, Version: r.Version,
		CancelReasonCode: r.CancelReason, FaultParty: r.FaultParty}
	if r.Status.failed() {
		m := r.earnings().Net
		out.RestaurantOwed = &m
	}
	return out
}

// settlement is what the restaurant is owed for an order that ended without a delivery, and the
// commission kept from it (doc 13 §6.2). Food that was never started pays nothing, and neither
// does a restaurant's own fault. Otherwise the restaurant gets the food value with the commission
// waived, except at the customer's door through the customer's fault, which settles as delivered.
func (r orderRow) settlement(from Status, fault string, atDoor bool) (owed, commission int64) {
	made := from == StatusPreparing || from == StatusReadyForPickup || from == StatusPickedUp
	if !made || fault == FaultRestaurant {
		return 0, 0
	}
	food := r.foodValue()
	if atDoor && fault == FaultCustomer {
		commission = r.commissionOn(food)
	}
	return food - commission, commission
}

func requireRole(p *auth.Principal, roles []auth.Role, msg string) error {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(roles...) {
		return apperr.Forbidden(apperr.CodeForbidden, msg)
	}
	return nil
}

func adminActor(p *auth.Principal, roles []auth.Role) actor {
	a := actor{kind: "ADMIN", id: &p.UserID}
	for _, r := range roles {
		if p.HasRole(r) {
			a.role = string(r)
			break
		}
	}
	return a
}

// reasonText checks a required free-text reason.
func reasonText(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if n := len([]rune(v)); n < 3 || n > maxNote {
		return "", apperr.Validation(apperr.FieldError{Field: field, Code: "OUT_OF_RANGE", Detail: "3 to 500 characters"})
	}
	return v, nil
}

// adminOrder reads the order for an ops command and hides orders outside the admin's cities.
func (s *service) adminOrder(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID, lock bool) (orderRow, error) {
	r, err := loadOrder(ctx, q, id, lock)
	if err != nil {
		return r, err
	}
	if !p.InCityScope(r.CityID) {
		return r, errOrderNotFound
	}
	return r, nil
}

// checkCancelReason looks the reason up in the catalogue (doc 13 §6.3) and checks its note.
func (s *service) checkCancelReason(ctx context.Context, code, note string) error {
	audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return apperr.Unavailable("", "Reason codes are unavailable right now.")
	}
	reasons, err := audit.ReasonCodes(ctx, "ORDER_CANCEL", "ADMIN")
	if err != nil {
		return err
	}
	i := slices.IndexFunc(reasons, func(r adminaudit.ReasonCode) bool { return r.Code == code })
	if i < 0 {
		codes := make([]string, len(reasons))
		for j, r := range reasons {
			codes[j] = r.Code
		}
		return apperr.Unprocessable(apperr.CodeReasonCodeInvalid, "Choose a reason from the list.").With("reasonCodes", codes)
	}
	if reasons[i].RequiresNote && len([]rune(note)) < 3 {
		return apperr.Validation(apperr.FieldError{Field: "note", Code: "REQUIRED", Detail: "say what happened"})
	}
	return nil
}

// AdminCancel cancels an order for ops or support (SM: O-09, O-11, O-13, O-16, and O-19 once the
// rider has the food).
func (s *service) AdminCancel(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, in AdminCancelInput) (AdminOrderResult, error) {
	var none AdminOrderResult
	if err := requireRole(p, cancelRoles, "You cannot cancel orders."); err != nil {
		return none, err
	}
	note := strings.TrimSpace(deref(in.Note))
	var bad []apperr.FieldError
	if !slices.Contains(FaultParties, in.FaultParty) {
		bad = append(bad, apperr.FieldError{Field: "faultParty", Code: "INVALID_ENUM", Detail: "must be one of " + strings.Join(FaultParties, ", ")})
	}
	if !slices.Contains([]string{"FULL", "PARTIAL", "NONE"}, in.RefundPolicy) {
		bad = append(bad, apperr.FieldError{Field: "refundPolicy", Code: "INVALID_ENUM", Detail: "must be FULL, PARTIAL or NONE"})
	}
	if len([]rune(note)) > maxNote {
		bad = append(bad, apperr.FieldError{Field: "note", Code: "TOO_LONG", Detail: "at most 500 characters"})
	}
	if len(bad) > 0 {
		return none, apperr.Validation(bad...)
	}
	if err := s.checkCancelReason(ctx, in.ReasonCode, note); err != nil {
		return none, err
	}
	hooks, err := s.deliveries()
	if err != nil {
		return none, err
	}
	// The step-up is checked before the transaction, so it does not need a second connection
	// inside it. If the food is picked up in between, the command is refused and tried again.
	before, err := s.adminOrder(ctx, s.deps.Pool, p, orderID, false)
	if err != nil {
		return none, err
	}
	afterPickup := before.Status == StatusPickedUp
	if afterPickup {
		if err := s.allowAfterPickup(ctx, p); err != nil {
			return none, err
		}
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (AdminOrderResult, error) {
		if err := hooks.LockDelivery(ctx, tx, orderID); err != nil {
			return none, err
		}
		r, err := s.adminOrder(ctx, tx, p, orderID, true)
		if err != nil {
			return none, err
		}
		if done, err := applied(ctx, tx, r.ID, commandID); err != nil || done {
			return r.adminResult(), err
		}
		switch {
		case !r.Status.live():
			return none, apperr.Conflict(apperr.CodeOrderNotCancellable,
				"This order is already "+humanStatus(r.Status)+", so it cannot be cancelled.").With("status", r.Status)
		case r.PaymentMethod != "COD":
			return none, apperr.Unprocessable(apperr.CodeFeatureDisabled,
				"Orders paid online cannot be cancelled here until refunds are available.")
		case in.RefundPolicy != "NONE" || in.RefundAmount != nil:
			return none, apperr.Validation(apperr.FieldError{Field: "refundPolicy", Code: "NOT_ALLOWED",
				Detail: "nothing was paid for a cash order, so there is nothing to refund"})
		case r.Status == StatusPickedUp && !afterPickup:
			return none, apperr.Conflict(apperr.CodeOrderStateConflict, "The rider has just picked this order up. Please refresh.")
		}
		now := s.deps.Clock.Now()
		from := r.Status
		owed, commission := r.settlement(from, in.FaultParty, false)
		if c := in.RestaurantCompensation; c != nil {
			if *c && owed == 0 {
				return none, apperr.Validation(apperr.FieldError{Field: "restaurantCompensation", Code: "NOT_ALLOWED",
					Detail: "the restaurant is not paid for this fault at this stage"})
			}
			if !*c {
				owed, commission = 0, 0
			}
		}
		pay := "UNPAID"
		if from == StatusPickedUp {
			pay = "COD_NOT_COLLECTED"
		}
		a := adminActor(p, cancelRoles)
		sets := [][2]any{{"cancelled_by_role", "ADMIN"}, {"cancelled_by_user_id", p.UserID},
			{"cancel_reason_code", in.ReasonCode}, {"fault_party", in.FaultParty}, {"closed_at", now},
			{"payment_status", pay}, {"restaurant_net_paise", owed}, {"commission_paise", commission}}
		if note != "" {
			sets = append(sets, [2]any{"cancel_reason_text", note})
		}
		if r, err = s.apply(ctx, tx, r, change{to: StatusCancelled, command: "Cancel", actor: a, reason: in.ReasonCode,
			note: note, commandID: commandID, meta: map[string]any{"faultParty": in.FaultParty}, sets: sets}, now); err != nil {
			return none, err
		}
		// SM: D-15 — cancel the delivery, if there is one, and free its rider.
		if err := hooks.OrderClosed(ctx, tx, r.ID); err != nil {
			return none, err
		}
		if in.FaultParty == FaultCustomer && from != StatusPlaced && from != StatusAccepted {
			if err := s.codStrike(ctx, tx, r); err != nil {
				return none, err
			}
		}
		if err := s.publish(ctx, tx, r, EventOrderCancelled, "OrderCancelled", a, map[string]any{
			"orderId": r.ID, "fromStatus": from, "cancelledByRole": "ADMIN", "reasonCode": in.ReasonCode,
			"faultParty": in.FaultParty, "refundPolicy": in.RefundPolicy,
		}, "order.cancelled"); err != nil {
			return none, err
		}
		reason := in.ReasonCode
		if note != "" {
			reason += ": " + note
		}
		return r.adminResult(), s.audit(ctx, tx, p, r, "order.cancel", reason, map[string]any{
			"status": fromTo(from, r.Status), "faultParty": in.FaultParty, "restaurantOwedPaise": owed,
		})
	})
}

func (s *service) allowAfterPickup(ctx context.Context, p *auth.Principal) error {
	if err := requireRole(p, afterPickupRoles, "Only ops can cancel an order the rider already has."); err != nil {
		return err
	}
	ident, ok := s.deps.Service(app.ServiceIdentity).(interface {
		RequireStepUp(ctx context.Context, p *auth.Principal) error
	})
	if !ok {
		return apperr.Unavailable("", "Sign-in service unavailable.")
	}
	return ident.RequireStepUp(ctx, p)
}

// codStrike counts an unpaid cash order against the customer (R5).
func (s *service) codStrike(ctx context.Context, tx pgx.Tx, r orderRow) error {
	if r.PaymentMethod != "COD" {
		return nil
	}
	us, ok := s.deps.Service(app.ServiceUsers).(users.Service)
	if !ok {
		return apperr.Unavailable("", "Accounts are unavailable right now.")
	}
	return us.AddCODStrike(ctx, tx, r.CustomerID)
}

func fromTo(from, to Status) map[string]string {
	return map[string]string{"from": string(from), "to": string(to)}
}

// audit writes one admin audit entry inside tx.
func (s *service) audit(ctx context.Context, tx pgx.Tx, p *auth.Principal, r orderRow, action, reason string, changes map[string]any) error {
	log, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return apperr.Unavailable("", "The audit log is unavailable right now.")
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	roles := make([]string, len(p.Roles))
	for i, role := range p.Roles {
		roles[i] = string(role)
	}
	return log.Record(ctx, tx, adminaudit.Entry{
		OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
		SessionID: p.SessionID, RequestID: obs.RequestID(ctx), CityID: r.CityID, Action: action, ResourceType: "order",
		ResourceID: r.ID, Outcome: adminaudit.OutcomeSuccess, Reason: reason, Changes: raw,
		RetentionClass: adminaudit.RetentionOps2Y,
	})
}

// onBehalf runs one of the restaurant's commands for ops (doc 13 §1.2): the same transition with
// the admin as the actor, a reason, and an audit entry.
func (s *service) onBehalf(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, action, reason string,
	run func(tx pgx.Tx, r orderRow, c change, now time.Time) (orderRow, error)) (AdminOrderResult, error) {
	var none AdminOrderResult
	if err := requireRole(p, onBehalfRoles, "Only ops can act for a restaurant."); err != nil {
		return none, err
	}
	reason, err := reasonText("reason", reason)
	if err != nil {
		return none, err
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (AdminOrderResult, error) {
		r, err := s.adminOrder(ctx, tx, p, orderID, true)
		if err != nil {
			return none, err
		}
		if done, err := applied(ctx, tx, r.ID, commandID); err != nil || done {
			return r.adminResult(), err
		}
		from := r.Status
		if r, err = run(tx, r, change{actor: adminActor(p, onBehalfRoles), note: reason, commandID: commandID,
			meta: map[string]any{"onBehalfOf": "RESTAURANT"}}, s.deps.Clock.Now()); err != nil {
			return none, err
		}
		return r.adminResult(), s.audit(ctx, tx, p, r, action, reason, map[string]any{
			"status": fromTo(from, r.Status), "onBehalfOf": "RESTAURANT", "prepTimeMinutes": r.PrepMin,
		})
	})
}

// AcceptOnBehalf accepts a new order for the restaurant (SM: O-06), inside the accept window.
func (s *service) AcceptOnBehalf(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, prep int, reason string) (AdminOrderResult, error) {
	if prep < MinPrepMinutes || prep > MaxPrepMinutes {
		return AdminOrderResult{}, apperr.Validation(apperr.FieldError{Field: "prepTimeMinutes", Code: "OUT_OF_RANGE",
			Detail: "must be 5 to 90 minutes"})
	}
	return s.onBehalf(ctx, p, orderID, commandID, "order.accept_on_behalf", reason,
		func(tx pgx.Tx, r orderRow, c change, now time.Time) (orderRow, error) {
			return s.accept(ctx, tx, r, prep, c, now)
		})
}

// ReadyOnBehalf marks an order ready for the restaurant (SM: O-12).
func (s *service) ReadyOnBehalf(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, reason string) (AdminOrderResult, error) {
	return s.onBehalf(ctx, p, orderID, commandID, "order.ready_on_behalf", reason,
		func(tx pgx.Tx, r orderRow, c change, now time.Time) (orderRow, error) {
			return s.markReady(ctx, tx, r, c, now)
		})
}

// UndeliverableInput is ops' verdict on a rider's undeliverable request.
type UndeliverableInput struct {
	OrderID    uuid.UUID
	Admin      *auth.Principal
	ReasonCode string
	FaultParty string
	Note       string
	Now        time.Time
}

// Undeliverable closes an order whose delivery failed at the door (SM: O-18). Dispatch calls it
// inside its own transaction, which holds the delivery's lock. It returns what the restaurant is
// owed, for the audit entry.
func (s *service) Undeliverable(ctx context.Context, tx pgx.Tx, in UndeliverableInput) (money.Money, error) {
	r, err := loadOrder(ctx, tx, in.OrderID, true)
	if err != nil {
		return money.Money{}, err
	}
	if r.Status != StatusPickedUp {
		return money.Money{}, invalidTransition(r.Status, "closed as undeliverable")
	}
	owed, commission := r.settlement(r.Status, in.FaultParty, true)
	a := adminActor(in.Admin, cancelRoles)
	sets := [][2]any{{"cancelled_by_role", "ADMIN"}, {"cancelled_by_user_id", in.Admin.UserID},
		{"cancel_reason_code", in.ReasonCode}, {"fault_party", in.FaultParty}, {"closed_at", in.Now},
		{"restaurant_net_paise", owed}, {"commission_paise", commission}}
	if in.Note != "" {
		sets = append(sets, [2]any{"cancel_reason_text", in.Note})
	}
	if r.PaymentMethod == "COD" {
		sets = append(sets, [2]any{"payment_status", "COD_NOT_COLLECTED"})
	}
	if r, err = s.apply(ctx, tx, r, change{to: StatusUndeliverable, command: "ConfirmUndeliverable", actor: a,
		reason: in.ReasonCode, note: in.Note, meta: map[string]any{"faultParty": in.FaultParty}, sets: sets}, in.Now); err != nil {
		return money.Money{}, err
	}
	if in.FaultParty == FaultCustomer {
		if err := s.codStrike(ctx, tx, r); err != nil {
			return money.Money{}, err
		}
	}
	return money.INR(money.Paise(owed)), s.publish(ctx, tx, r, EventOrderUndeliverable, "OrderUndeliverable", a, map[string]any{
		"orderId": r.ID, "reasonCode": in.ReasonCode, "faultParty": in.FaultParty,
	}, "order.undeliverable")
}

// ---- HTTP ----

// adminHost serves a route on the admin host to admins holding one of roles.
func adminHost(roles []auth.Role, fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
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

// adminCommand serves one ops command: the order id, the Idempotency-Key and the body T.
func adminCommand[T any](roles []auth.Role, command string,
	run func(ctx context.Context, p *auth.Principal, orderID, commandID uuid.UUID, body T) (AdminOrderResult, error)) http.HandlerFunc {
	return adminHost(roles, func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		out, err := func() (AdminOrderResult, error) {
			id, err := pathID(r, "orderId", "Order")
			if err != nil {
				return AdminOrderResult{}, err
			}
			key, err := idempotencyKey(r)
			if err != nil {
				return AdminOrderResult{}, err
			}
			body, err := httpx.DecodeJSON[T](w, r, maxBody)
			if err != nil {
				return AdminOrderResult{}, err
			}
			// The command name is part of the id, so a key reused for another command is not taken
			// for a retry of this one.
			return run(r.Context(), p, id, uuid.NewSHA1(commandNS, []byte(command+":"+key)), body)
		}()
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		setETag(w, out.Version)
		httpx.JSON(w, http.StatusOK, out)
	})
}

type acceptOnBehalfBody struct {
	PrepTimeMinutes int    `json:"prepTimeMinutes"`
	Reason          string `json:"reason"`
}

type reasonOnlyBody struct {
	Reason string `json:"reason"`
}

func (s *service) registerAdminRoutes(mux *httpx.Mux) {
	const base = "POST /api/v1/admin/orders/{orderId}/"
	mux.Handle(base+"cancel", adminCommand(cancelRoles, "cancel", s.AdminCancel))
	mux.Handle(base+"accept-on-behalf", adminCommand(onBehalfRoles, "accept-on-behalf",
		func(ctx context.Context, p *auth.Principal, id, cmd uuid.UUID, b acceptOnBehalfBody) (AdminOrderResult, error) {
			return s.AcceptOnBehalf(ctx, p, id, cmd, b.PrepTimeMinutes, b.Reason)
		}))
	mux.Handle(base+"ready-on-behalf", adminCommand(onBehalfRoles, "ready-on-behalf",
		func(ctx context.Context, p *auth.Principal, id, cmd uuid.UUID, b reasonOnlyBody) (AdminOrderResult, error) {
			return s.ReadyOnBehalf(ctx, p, id, cmd, b.Reason)
		}))
}
