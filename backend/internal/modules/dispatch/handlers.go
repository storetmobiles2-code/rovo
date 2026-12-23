package dispatch

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

const maxBody = 4 << 10

func (s *service) registerRoutes(mux *httpx.Mux, _ *app.Deps) {
	rd := func(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc { return riderHost(fn) }
	mux.Handle("POST /api/v1/rider/applications", rd(s.handleApply))
	mux.Handle("POST /api/v1/rider/applications/submit", rd(s.handleSubmit))
	mux.Handle("GET /api/v1/rider/me", rd(s.handleMe))
	mux.Handle("PUT /api/v1/rider/availability", rd(s.handleAvailability))
	mux.Handle("GET /api/v1/rider/cash", rd(s.handleCash))
	mux.Handle("GET /api/v1/rider/history", rd(s.handleHistory))
	mux.Handle("GET /api/v1/rider/deliveries/active", rd(s.handleActive))
	mux.Handle("GET /api/v1/rider/deliveries/{deliveryId}", rd(s.handleRiderDelivery))
	for _, step := range []string{MilestoneArrivedAtRestaurant, MilestonePickedUp, MilestoneArrivedAtDrop, MilestoneDelivered} {
		mux.Handle("POST /api/v1/rider/deliveries/{deliveryId}/"+step, rd(s.handleMilestone(step)))
	}

	ad := func(fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
		return adminHost(opsRoles, fn)
	}
	// Finance reads partners (cash in hand) but changes nothing.
	view := func(fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
		return adminHost(viewRoles, fn)
	}
	mux.Handle("GET /api/v1/admin/riders", view(s.handleAdminRiders))
	mux.Handle("GET /api/v1/admin/riders/{id}", view(s.handleAdminRider))
	mux.Handle("POST /api/v1/admin/riders/{id}/approve", ad(s.handleApprove))
	mux.Handle("POST /api/v1/admin/riders/{id}/reject", ad(s.handleReject))
	mux.Handle("POST /api/v1/admin/riders/{id}/suspend", ad(s.handleSuspend))
	mux.Handle("POST /api/v1/admin/riders/{id}/reinstate", ad(s.handleReinstate))
	mux.Handle("POST /api/v1/admin/riders/{id}/cash-adjustments", ad(s.handleCashAdjust))
	mux.Handle("GET /api/v1/admin/deliveries", ad(s.handleAdminDeliveries))
	mux.Handle("POST /api/v1/admin/deliveries/{deliveryId}/assign", ad(s.handleAssign))
	mux.Handle("POST /api/v1/admin/deliveries/{deliveryId}/unassign", ad(s.handleUnassign))
	s.registerUndeliverableRoutes(mux)
	s.registerDocumentRoutes(mux)
}

// riderHost serves a route on the rider host to a signed-in person. Whether they are an active
// rider is checked against their rider record, not the token. Other hosts get 404.
func riderHost(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceRider {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		p := httpx.Principal(r)
		if p == nil || p.UserID == uuid.Nil {
			httpx.Error(w, r, apperr.Unauthenticated(apperr.CodeUnauthenticated, "Authentication required."))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fn(w, r, p.UserID)
	}
}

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

func pathID(r *http.Request, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, apperr.NotFound(what + " not found.")
	}
	return id, nil
}

func setETag(w http.ResponseWriter, version int) {
	w.Header().Set("ETag", `"v`+strconv.Itoa(version)+`"`)
}

// respond writes v, or the error.
func respond[T any](w http.ResponseWriter, r *http.Request, status int, v T, version int, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if version > 0 {
		setETag(w, version)
	}
	httpx.JSON(w, status, v)
}

// ---- Rider ----

type applicationCreated struct {
	RiderID uuid.UUID `json:"riderId"`
	Status  string    `json:"status"`
	Rider   Rider     `json:"rider"`
}

func (s *service) handleApply(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	in, err := httpx.DecodeJSON[Application](w, r, maxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	rider, created, err := s.Apply(r.Context(), userID, in)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respond(w, r, status, applicationCreated{RiderID: rider.ID, Status: rider.Status, Rider: rider}, rider.Version, err)
}

func (s *service) handleSubmit(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	rider, err := s.Submit(r.Context(), userID)
	respond(w, r, http.StatusOK, rider, rider.Version, err)
}

func (s *service) handleMe(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	rider, err := s.Me(r.Context(), userID)
	respond(w, r, http.StatusOK, rider, rider.Version, err)
}

type availabilityBody struct {
	State    string `json:"state"`
	Location struct {
		Lat       float64 `json:"lat"`
		Lng       float64 `json:"lng"`
		AccuracyM *int    `json:"accuracyM"`
	} `json:"location"`
}

func (s *service) handleAvailability(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	in, err := httpx.DecodeJSON[availabilityBody](w, r, maxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	rider, err := s.SetAvailability(r.Context(), userID, in.State, LatLng{Lat: in.Location.Lat, Lng: in.Location.Lng})
	respond(w, r, http.StatusOK, rider, rider.Version, err)
}

func (s *service) handleCash(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	c, err := s.Cash(r.Context(), userID)
	respond(w, r, http.StatusOK, c, 0, err)
}

func (s *service) handleActive(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	d, err := s.ActiveDelivery(r.Context(), userID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if d == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("null\n"))
		return
	}
	setETag(w, d.Version)
	httpx.JSON(w, http.StatusOK, d)
}

func (s *service) handleRiderDelivery(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	id, err := pathID(r, "deliveryId", "Delivery")
	var d RiderDelivery
	if err == nil {
		d, err = s.RiderDeliveryGet(r.Context(), userID, id)
	}
	respond(w, r, http.StatusOK, d, d.Version, err)
}

// milestoneBody is DeliveryMilestoneRequest with the fields picked-up and delivered add.
type milestoneBody struct {
	ClientEventID   uuid.UUID    `json:"clientEventId"`
	OccurredAt      string       `json:"occurredAt"`
	Location        locationBody `json:"location"`
	ExpectedVersion *int         `json:"expectedVersion"`
	PickupPin       *string      `json:"pickupPin"`
	CODCollected    *money.Money `json:"codCollected"`
	DeliveryCode    *string      `json:"deliveryCode"`
}

type locationBody struct {
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	AccuracyM *int    `json:"accuracyM"`
}

func (s *service) handleMilestone(step string) func(http.ResponseWriter, *http.Request, uuid.UUID) {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
		var d RiderDelivery
		err := func() error {
			id, err := pathID(r, "deliveryId", "Delivery")
			if err != nil {
				return err
			}
			in, err := httpx.DecodeJSON[milestoneBody](w, r, maxBody)
			if err != nil {
				return err
			}
			mi := MilestoneInput{ClientEventID: in.ClientEventID, Location: LatLng{Lat: in.Location.Lat, Lng: in.Location.Lng},
				ExpectedVersion: in.ExpectedVersion, PickupPin: in.PickupPin, CODCollected: in.CODCollected, DeliveryCode: in.DeliveryCode}
			if in.OccurredAt != "" {
				t, err := parseTime(in.OccurredAt)
				if err != nil {
					return fieldErr("occurredAt", "INVALID_FORMAT", "use an RFC 3339 time")
				}
				mi.OccurredAt = t
			}
			if v := strings.TrimSpace(r.Header.Get("If-Match")); v != "" && mi.ExpectedVersion == nil {
				n, err := strconv.Atoi(strings.TrimPrefix(strings.Trim(strings.TrimPrefix(v, "W/"), `"`), "v"))
				if err != nil || n < 1 {
					return apperr.BadRequest(apperr.CodeValidationFailed, `If-Match must look like "v3".`)
				}
				mi.ExpectedVersion = &n
			}
			d, err = s.Milestone(r.Context(), userID, id, step, mi)
			return err
		}()
		respond(w, r, http.StatusOK, d, d.Version, err)
	}
}

// ---- Admin ----

type ridersPage struct {
	Items      []Rider `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

func splitList(raw string) []string {
	if raw = strings.TrimSpace(raw); raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

func (s *service) handleAdminRiders(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	v := r.URL.Query()
	items, err := s.AdminRiders(r.Context(), p, RiderFilter{Statuses: splitList(v.Get("status")), States: splitList(v.Get("state")), Query: v.Get("q")})
	respond(w, r, http.StatusOK, ridersPage{Items: items}, 0, err)
}

func (s *service) handleAdminRider(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) { return s.AdminRider(r.Context(), p, id) })
}

func (s *service) riderCommand(w http.ResponseWriter, r *http.Request, run func(id uuid.UUID) (Rider, error)) {
	id, err := pathID(r, "id", "Rider")
	var rider Rider
	if err == nil {
		rider, err = run(id)
	}
	respond(w, r, http.StatusOK, rider, rider.Version, err)
}

type reasonBody struct {
	Reason string `json:"reason"`
}

type reasonCodeBody struct {
	ReasonCode string  `json:"reasonCode"`
	Note       *string `json:"note"`
}

func (s *service) handleApprove(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) { return s.Approve(r.Context(), p, id) })
}

func (s *service) handleReject(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) {
		in, err := httpx.DecodeJSON[reasonBody](w, r, maxBody)
		if err != nil {
			return Rider{}, err
		}
		return s.Reject(r.Context(), p, id, in.Reason)
	})
}

func (s *service) handleSuspend(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) {
		in, err := httpx.DecodeJSON[reasonCodeBody](w, r, maxBody)
		if err != nil {
			return Rider{}, err
		}
		note := ""
		if in.Note != nil {
			note = *in.Note
		}
		return s.Suspend(r.Context(), p, id, in.ReasonCode, note)
	})
}

func (s *service) handleReinstate(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) {
		in, err := httpx.DecodeJSON[reasonBody](w, r, maxBody)
		if err != nil {
			return Rider{}, err
		}
		return s.Reinstate(r.Context(), p, id, in.Reason)
	})
}

type cashAdjustBody struct {
	Amount    money.Money `json:"amount"`
	Direction string      `json:"direction"`
	Reason    string      `json:"reason"`
}

func (s *service) handleCashAdjust(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) {
		in, err := httpx.DecodeJSON[cashAdjustBody](w, r, maxBody)
		if err != nil {
			return Rider{}, err
		}
		return s.AdjustCash(r.Context(), p, id, in.Amount, in.Direction, in.Reason)
	})
}

type deliveriesPage struct {
	Items      []AdminDelivery `json:"items"`
	NextCursor *string         `json:"nextCursor"`
}

func (s *service) handleAdminDeliveries(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	items, err := s.AdminDeliveries(r.Context(), p, splitList(r.URL.Query().Get("status")))
	respond(w, r, http.StatusOK, deliveriesPage{Items: items}, 0, err)
}

func (s *service) deliveryCommand(w http.ResponseWriter, r *http.Request, run func(id uuid.UUID) (AdminDelivery, error)) {
	id, err := pathID(r, "deliveryId", "Delivery")
	var d AdminDelivery
	if err == nil {
		d, err = run(id)
	}
	respond(w, r, http.StatusOK, d, d.Version, err)
}

func (s *service) handleAssign(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.deliveryCommand(w, r, func(id uuid.UUID) (AdminDelivery, error) {
		in, err := httpx.DecodeJSON[AssignInput](w, r, maxBody)
		if err != nil {
			return AdminDelivery{}, err
		}
		return s.Assign(r.Context(), p, id, in)
	})
}

type unassignBody struct {
	Reason       string `json:"reason"`
	RiderOffline bool   `json:"riderOffline"`
}

func (s *service) handleUnassign(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.deliveryCommand(w, r, func(id uuid.UUID) (AdminDelivery, error) {
		in, err := httpx.DecodeJSON[unassignBody](w, r, maxBody)
		if err != nil {
			return AdminDelivery{}, err
		}
		return s.Unassign(r.Context(), p, id, in.Reason, in.RiderOffline)
	})
}

func parseTime(v string) (time.Time, error) { return time.Parse(time.RFC3339Nano, v) }
