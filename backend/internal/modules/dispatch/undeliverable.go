package dispatch

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// When the handover fails (doc 13 D-11, D-11r, D-12). At the customer's door the rider reports
// why they cannot deliver; the delivery stays AT_DROP with an open request, and "delivered" is
// refused while it is open. Ops or support then either ask the rider to try again, which clears
// the request, or confirm, which fails the delivery, frees the rider with no cash added, and
// closes the order as UNDELIVERABLE.

// Rules for "the customer cannot be reached" (doc 13 §5.1).
const (
	DropWait              = 10 * time.Minute // delivery.drop_wait_s
	UndeliverableMinCalls = 2                // delivery.undeliverable_min_calls
)

const reasonUnreachable = "CUSTOMER_UNREACHABLE"

// undeliverableRoles decide a rider's request (doc 13 D-11r, D-12: support and ops).
var undeliverableRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminSupport}

// UndeliverableRequest is a rider's open request to give up on a delivery.
type UndeliverableRequest struct {
	ReasonCode  string    `json:"reasonCode"`
	Note        *string   `json:"note"`
	RequestedAt time.Time `json:"requestedAt"`
}

// AdminUndeliverableRequest adds what ops weigh the request against.
type AdminUndeliverableRequest struct {
	UndeliverableRequest
	CallAttempts int        `json:"callAttempts"`
	AtDropAt     *time.Time `json:"atDropAt"`
}

// RiderUndeliverable tells the rider's app where a failed handover stands and what must happen
// before they can report that the customer cannot be reached.
type RiderUndeliverable struct {
	Request       *UndeliverableRequest `json:"request"`
	Reply         *string               `json:"reply"` // what ops said when they asked for another try
	CallAttempts  int                   `json:"callAttempts"`
	CallsRequired int                   `json:"callsRequired"`
	WaitUntil     *time.Time            `json:"waitUntil"`
}

func (s *service) riderUndeliverable(ctx context.Context, q db.Querier, deliveryID uuid.UUID) (RiderUndeliverable, error) {
	v := RiderUndeliverable{CallsRequired: UndeliverableMinCalls}
	var (
		status          string
		at, requestedAt *time.Time
		reason, note    *string
	)
	if err := q.QueryRow(ctx, `SELECT status, at_drop_at, call_attempts, undeliverable_requested_at,
		undeliverable_reason_code, undeliverable_note, undeliverable_reply FROM deliveries WHERE id = $1`, deliveryID).
		Scan(&status, &at, &v.CallAttempts, &requestedAt, &reason, &note, &v.Reply); err != nil {
		return v, err
	}
	if status != DeliveryAtDrop {
		v.Reply = nil
		return v, nil
	}
	if at != nil {
		until := at.Add(DropWait)
		v.WaitUntil = &until
	}
	if requestedAt != nil && reason != nil {
		v.Request = &UndeliverableRequest{ReasonCode: *reason, Note: note, RequestedAt: *requestedAt}
	}
	return v, nil
}

func replayed(ctx context.Context, tx pgx.Tx, deliveryID, commandID uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_status_history WHERE delivery_id = $1 AND command_id = $2)`,
		deliveryID, commandID).Scan(&ok)
	return ok, err
}

// failReason finds a delivery-failure reason in the catalogue (doc 13 §6.3).
func (s *service) failReason(ctx context.Context, code, note string) error {
	audit, ok := s.audit()
	if !ok {
		return apperr.Unavailable("", "Reason codes are unavailable right now.")
	}
	reasons, err := audit.ReasonCodes(ctx, "DELIVERY_FAIL", "RIDER")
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
		return fieldErr("note", "REQUIRED", "say what happened")
	}
	return nil
}

// RequestUndeliverable reports that the rider cannot hand the order over (SM: D-11).
func (s *service) RequestUndeliverable(ctx context.Context, userID, deliveryID, commandID uuid.UUID, reason, note string) (RiderDelivery, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 500 {
		return RiderDelivery{}, fieldErr("note", "TOO_LONG", "at most 500 characters")
	}
	if err := s.failReason(ctx, reason, note); err != nil {
		return RiderDelivery{}, err
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (RiderDelivery, error) {
		r, err := s.activeRiderOf(ctx, tx, userID)
		if err != nil {
			return RiderDelivery{}, err
		}
		d, err := s.lockDelivery(ctx, tx, `id = $1 AND rider_id = $2`, deliveryID, r.ID)
		if err != nil {
			return RiderDelivery{}, err
		}
		if done, err := replayed(ctx, tx, d.id, commandID); err != nil {
			return RiderDelivery{}, err
		} else if done {
			return s.riderView(ctx, tx, d.id)
		}
		if d.status != DeliveryAtDrop {
			return RiderDelivery{}, apperr.Conflict(apperr.CodeDeliveryInvalidTransition,
				"You can report this once you have reached the customer.").With("currentStatus", d.status)
		}
		if d.undeliverable {
			return RiderDelivery{}, errRequestOpen
		}
		now := s.deps.Clock.Now()
		if reason == reasonUnreachable {
			u, err := s.riderUndeliverable(ctx, tx, d.id)
			if err != nil {
				return RiderDelivery{}, err
			}
			if u.CallAttempts < UndeliverableMinCalls || (u.WaitUntil != nil && now.Before(*u.WaitUntil)) {
				return RiderDelivery{}, apperr.Unprocessable(apperr.CodeUndeliverablePrecondition,
					"Call the customer at least twice and wait 10 minutes at the address first.").
					With("callAttempts", u.CallAttempts).With("callsRequired", UndeliverableMinCalls).With("waitUntil", u.WaitUntil)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE deliveries SET undeliverable_requested_at = $2, undeliverable_reason_code = $3,
			undeliverable_note = NULLIF($4, ''), undeliverable_reply = NULL, undeliverable_replied_at = NULL,
			version = version + 1 WHERE id = $1`, d.id, now, reason, note); err != nil {
			return RiderDelivery{}, err
		}
		a := actor{kind: "RIDER", userID: &userID, riderID: &r.ID}
		if err := s.history(ctx, tx, d.id, &d.status, DeliveryAtDrop, "RequestUndeliverable", a, &reason, &commandID, nil, nil); err != nil {
			return RiderDelivery{}, err
		}
		return s.riderView(ctx, tx, d.id)
	})
}

// CallAttempt logs one tap on the call button (doc 11). The number itself is never logged.
func (s *service) CallAttempt(ctx context.Context, userID, deliveryID, tapID uuid.UUID, at time.Time, loc *LatLng) (int, error) {
	now := s.deps.Clock.Now()
	if at.IsZero() || at.After(now) {
		at = now
	}
	var lat, lng *float64
	if loc != nil {
		if !loc.valid() {
			return 0, apperr.Validation(apperr.FieldError{Field: "location", Code: apperr.CodeInvalidLocation, Detail: "not a valid location"})
		}
		lat, lng = &loc.Lat, &loc.Lng
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (int, error) {
		r, err := s.activeRiderOf(ctx, tx, userID)
		if err != nil {
			return 0, err
		}
		d, err := s.lockDelivery(ctx, tx, `id = $1 AND rider_id = $2`, deliveryID, r.ID)
		if err != nil {
			return 0, err
		}
		if d.status != DeliveryPickedUp && d.status != DeliveryAtDrop {
			return 0, apperr.Conflict(apperr.CodeDeliveryInvalidTransition, "You can call the customer once you have the food.").
				With("currentStatus", d.status)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO contact_tap_log (id, delivery_id, order_id, actor_type, actor_user_id,
			target_type, channel, location, tapped_at)
			VALUES ($1, $2, $3, 'RIDER', $4, 'CUSTOMER', 'TEL_LINK',
			        CASE WHEN $5::float8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($6, $5), 4326)::geography END, $7)
			ON CONFLICT (id) DO NOTHING`, tapID, d.id, d.orderID, userID, lat, lng, at)
		if err != nil {
			return 0, err
		}
		var n int
		err = tx.QueryRow(ctx, `UPDATE deliveries SET call_attempts = LEAST(call_attempts + $2, 1000) WHERE id = $1
			RETURNING call_attempts`, d.id, tag.RowsAffected()).Scan(&n)
		return n, err
	})
}

var errRequestOpen = apperr.Conflict(apperr.CodeUndeliverableRequestOpen,
	"You reported that this order cannot be delivered. Wait for the rovo team to answer.")

// decideUndeliverable runs ops' answer to an open request under the delivery's lock.
func (s *service) decideUndeliverable(ctx context.Context, p *auth.Principal, deliveryID, commandID uuid.UUID,
	run func(tx pgx.Tx, d deliveryRow, reason string, now time.Time) error) (AdminDelivery, error) {
	if err := adminWith(p, undeliverableRoles, "You cannot decide failed deliveries."); err != nil {
		return AdminDelivery{}, err
	}
	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (AdminDelivery, error) {
		d, err := s.lockDelivery(ctx, tx, `id = $1`, deliveryID)
		if err != nil {
			return AdminDelivery{}, err
		}
		if !p.InCityScope(d.cityID) {
			return AdminDelivery{}, errDeliveryNotFound
		}
		done, err := replayed(ctx, tx, d.id, commandID)
		if err != nil {
			return AdminDelivery{}, err
		}
		if !done {
			if d.status != DeliveryAtDrop || !d.undeliverable {
				return AdminDelivery{}, apperr.Conflict(apperr.CodeDeliveryInvalidTransition,
					"The rider has no open request on this delivery.").With("currentStatus", d.status)
			}
			var reason string
			if err := tx.QueryRow(ctx, `SELECT undeliverable_reason_code FROM deliveries WHERE id = $1`, d.id).Scan(&reason); err != nil {
				return AdminDelivery{}, err
			}
			if err := run(tx, d, reason, s.deps.Clock.Now()); err != nil {
				return AdminDelivery{}, err
			}
		}
		return s.adminDelivery(ctx, tx, d.id)
	})
	// Support decides from the order view and does not see riders' numbers.
	if err == nil && out.Rider != nil && !p.HasRole(opsRoles...) {
		out.Rider.Phone = nil
	}
	return out, err
}

// ConfirmUndeliverable fails the delivery and closes the order (SM: D-12, O-18).
func (s *service) ConfirmUndeliverable(ctx context.Context, p *auth.Principal, deliveryID, commandID uuid.UUID, fault, note string) (AdminDelivery, error) {
	if !slices.Contains(ordering.FaultParties, fault) {
		return AdminDelivery{}, fieldErr("faultParty", "INVALID_ENUM", "must be one of "+strings.Join(ordering.FaultParties, ", "))
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 500 {
		return AdminDelivery{}, fieldErr("note", "TOO_LONG", "at most 500 characters")
	}
	ord, err := s.ordering()
	if err != nil {
		return AdminDelivery{}, err
	}
	return s.decideUndeliverable(ctx, p, deliveryID, commandID, func(tx pgx.Tx, d deliveryRow, reason string, now time.Time) error {
		if _, err := tx.Exec(ctx, `UPDATE deliveries SET status = 'FAILED', failed_at = $2, close_reason_code = $3,
			version = version + 1 WHERE id = $1`, d.id, now, reason); err != nil {
			return err
		}
		owed, err := ord.Undeliverable(ctx, tx, ordering.UndeliverableInput{OrderID: d.orderID, Admin: p, ReasonCode: reason,
			FaultParty: fault, Note: note, Now: now})
		if err != nil {
			return err
		}
		// The rider collected nothing, so nothing is added to their cash.
		if err := s.freeRider(ctx, tx, *d.riderID, 0); err != nil {
			return err
		}
		a := actor{kind: "ADMIN", userID: &p.UserID, riderID: d.riderID}
		if err := s.history(ctx, tx, d.id, &d.status, DeliveryFailed, "ConfirmUndeliverable", a, &reason, &commandID, nil, nil); err != nil {
			return err
		}
		why := reason
		if note != "" {
			why += ": " + note
		}
		return s.record(ctx, tx, p, d.cityID, "delivery.undeliverable_confirm", "delivery", d.id, why, map[string]any{
			"status": map[string]string{"from": d.status, "to": DeliveryFailed}, "orderId": d.orderID,
			"faultParty": fault, "restaurantOwedPaise": owed.AmountPaise,
		})
	})
}

// RejectUndeliverable sends the rider back to try again (SM: D-11r). The note is shown to them.
func (s *service) RejectUndeliverable(ctx context.Context, p *auth.Principal, deliveryID, commandID uuid.UUID, note string) (AdminDelivery, error) {
	note, err := trimLen("note", note, 3, 500)
	if err != nil {
		return AdminDelivery{}, err
	}
	return s.decideUndeliverable(ctx, p, deliveryID, commandID, func(tx pgx.Tx, d deliveryRow, reason string, now time.Time) error {
		if _, err := tx.Exec(ctx, `UPDATE deliveries SET undeliverable_requested_at = NULL, undeliverable_reason_code = NULL,
			undeliverable_note = NULL, undeliverable_reply = $2, undeliverable_replied_at = $3, version = version + 1
			WHERE id = $1`, d.id, note, now); err != nil {
			return err
		}
		a := actor{kind: "ADMIN", userID: &p.UserID, riderID: d.riderID}
		if err := s.history(ctx, tx, d.id, &d.status, DeliveryAtDrop, "RejectUndeliverableRequest", a, &reason, &commandID, nil, nil); err != nil {
			return err
		}
		return s.record(ctx, tx, p, d.cityID, "delivery.undeliverable_reject", "delivery", d.id, note, map[string]any{
			"orderId": d.orderID, "requestReason": reason,
		})
	})
}

// ---- HTTP ----

var commandNS = uuid.NewSHA1(uuid.NameSpaceURL, []byte("rovo/dispatch/command"))

// commandID turns the Idempotency-Key into the id stored with the change, so a retried command is
// answered with the current state (doc 13 §7.2).
func commandID(r *http.Request, command string) (uuid.UUID, error) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		return uuid.Nil, apperr.BadRequest(apperr.CodeIdempotencyKeyRequired,
			"An Idempotency-Key header of 8 to 128 characters is required.")
	}
	return uuid.NewSHA1(commandNS, []byte(command+":"+key)), nil
}

func (s *service) registerUndeliverableRoutes(mux *httpx.Mux) {
	mux.Handle("POST /api/v1/rider/deliveries/{deliveryId}/undeliverable-requests", riderHost(s.handleUndeliverableRequest))
	mux.Handle("POST /api/v1/rider/deliveries/{deliveryId}/call-attempts", riderHost(s.handleCallAttempt))
	mux.Handle("POST /api/v1/admin/deliveries/{deliveryId}/undeliverable/confirm", adminHost(undeliverableRoles, s.handleUndeliverableConfirm))
	mux.Handle("POST /api/v1/admin/deliveries/{deliveryId}/undeliverable/reject", adminHost(undeliverableRoles, s.handleUndeliverableReject))
}

// riderInput reads the delivery id, the command id and the body of a rider command.
func riderInput[T any](w http.ResponseWriter, r *http.Request, command string) (id, cmd uuid.UUID, in T, err error) {
	if id, err = pathID(r, "deliveryId", "Delivery"); err != nil {
		return
	}
	if cmd, err = commandID(r, command+":"+id.String()); err != nil {
		return
	}
	in, err = httpx.DecodeJSON[T](w, r, maxBody)
	return
}

func (s *service) handleUndeliverableRequest(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	id, cmd, in, err := riderInput[reasonCodeBody](w, r, "undeliverable-request")
	var d RiderDelivery
	if err == nil {
		d, err = s.RequestUndeliverable(r.Context(), userID, id, cmd, in.ReasonCode, deref(in.Note))
	}
	respond(w, r, http.StatusOK, d, d.Version, err)
}

type callAttemptBody struct {
	At       string        `json:"at"`
	Location *locationBody `json:"location"`
}

type callAttemptResult struct {
	CallAttempts int `json:"callAttempts"`
}

func (s *service) handleCallAttempt(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	id, cmd, in, err := riderInput[callAttemptBody](w, r, "call-attempt")
	var out callAttemptResult
	if err == nil {
		var at time.Time
		if in.At != "" {
			if at, err = parseTime(in.At); err != nil {
				err = fieldErr("at", "INVALID_FORMAT", "use an RFC 3339 time")
			}
		}
		var loc *LatLng
		if in.Location != nil {
			loc = &LatLng{Lat: in.Location.Lat, Lng: in.Location.Lng}
		}
		if err == nil {
			out.CallAttempts, err = s.CallAttempt(r.Context(), userID, id, cmd, at, loc)
		}
	}
	respond(w, r, http.StatusOK, out, 0, err)
}

type undeliverableConfirmBody struct {
	FaultParty string  `json:"faultParty"`
	Note       *string `json:"note"`
}

type noteBody struct {
	Note string `json:"note"`
}

func (s *service) handleUndeliverableConfirm(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.deliveryCommand(w, r, func(id uuid.UUID) (AdminDelivery, error) {
		cmd, err := commandID(r, "undeliverable-confirm")
		if err != nil {
			return AdminDelivery{}, err
		}
		in, err := httpx.DecodeJSON[undeliverableConfirmBody](w, r, maxBody)
		if err != nil {
			return AdminDelivery{}, err
		}
		return s.ConfirmUndeliverable(r.Context(), p, id, cmd, in.FaultParty, deref(in.Note))
	})
}

func (s *service) handleUndeliverableReject(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.deliveryCommand(w, r, func(id uuid.UUID) (AdminDelivery, error) {
		cmd, err := commandID(r, "undeliverable-reject")
		if err != nil {
			return AdminDelivery{}, err
		}
		in, err := httpx.DecodeJSON[noteBody](w, r, maxBody)
		if err != nil {
			return AdminDelivery{}, err
		}
		return s.RejectUndeliverable(r.Context(), p, id, cmd, in.Note)
	})
}
