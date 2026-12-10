package catalog

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

func (s *service) registerAdminRoutes(mux *httpx.Mux) {
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request, *auth.Principal)) {
		mux.Handle(pattern, adminOnly(fn))
	}
	h("GET /api/v1/admin/restaurant-applications", s.handleAdminApplications)
	h("GET /api/v1/admin/restaurants", s.handleAdminRestaurants)
	h("GET /api/v1/admin/restaurants/{id}", s.handleAdminGet)
	h("PATCH /api/v1/admin/restaurants/{id}", s.handleAdminUpdate)
	h("POST /api/v1/admin/restaurants/{id}/approve", s.handleApprove)
	h("POST /api/v1/admin/restaurants/{id}/request-changes", s.handleRequestChanges)
	h("POST /api/v1/admin/restaurants/{id}/reject", s.handleReject)
	h("POST /api/v1/admin/restaurants/{id}/suspend", s.handleSuspend)
	h("POST /api/v1/admin/restaurants/{id}/reinstate", s.handleReinstate)
}

// adminOnly serves a route on the admin host to ops and super admins.
func adminOnly(fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		httpx.Require(reviewRoles...)(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, httpx.Principal(r))
		})(w, r)
	}
}

type adminListResponse struct {
	Items      []AdminRestaurant `json:"items"`
	NextCursor *string           `json:"nextCursor"`
}

func (s *service) adminList(w http.ResponseWriter, r *http.Request, p *auth.Principal, defaultStatuses []string) {
	v := r.URL.Query()
	f := AdminFilter{Statuses: defaultStatuses, Query: v.Get("q"), Limit: defaultPageSize}
	if raw := v.Get("status"); raw != "" {
		f.Statuses = strings.Split(raw, ",")
	}
	if raw := v.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxPageSize {
			httpx.Error(w, r, fieldErr("limit", "OUT_OF_RANGE", "must be between 1 and 100"))
			return
		}
		f.Limit = n
	}
	if raw := v.Get("cursor"); raw != "" {
		off, err := s.decodeCursor(raw)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		f.Offset = off
	}
	page, err := s.AdminList(r.Context(), p, f)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	out := adminListResponse{Items: page.Items}
	if page.NextOffset >= 0 {
		c := s.encodeCursor(page.NextOffset)
		out.NextCursor = &c
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *service) handleAdminApplications(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminList(w, r, p, []string{StatusSubmitted})
}

func (s *service) handleAdminRestaurants(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminList(w, r, p, nil)
}

func adminID(r *http.Request) (uuid.UUID, error) { return pathID(r, "id", "Restaurant") }

func writeAdmin(w http.ResponseWriter, a AdminRestaurant) {
	setETag(w, a.Version)
	httpx.JSON(w, http.StatusOK, a)
}

func (s *service) handleAdminGet(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	id, err := adminID(r)
	if err == nil {
		var a AdminRestaurant
		if a, err = s.AdminGet(r.Context(), p, id); err == nil {
			writeAdmin(w, a)
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminUpdate(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	err := func() error {
		id, err := adminID(r)
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[AdminPatch](w, r, 4<<10)
		if err != nil {
			return err
		}
		a, err := s.AdminUpdate(r.Context(), p, id, v, in)
		if err != nil {
			return err
		}
		writeAdmin(w, a)
		return nil
	}()
	if err != nil {
		httpx.Error(w, r, err)
	}
}

type reasonCodeBody struct {
	ReasonCode string  `json:"reasonCode"`
	Note       *string `json:"note"`
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (s *service) adminCommand(w http.ResponseWriter, r *http.Request, run func(id uuid.UUID) (AdminRestaurant, error)) {
	id, err := adminID(r)
	if err == nil {
		var a AdminRestaurant
		if a, err = run(id); err == nil {
			writeAdmin(w, a)
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleApprove(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminCommand(w, r, func(id uuid.UUID) (AdminRestaurant, error) { return s.Approve(r.Context(), p, id) })
}

func (s *service) handleRequestChanges(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminCommand(w, r, func(id uuid.UUID) (AdminRestaurant, error) {
		in, err := httpx.DecodeJSON[reasonBody](w, r, 4<<10)
		if err != nil {
			return AdminRestaurant{}, err
		}
		return s.RequestChanges(r.Context(), p, id, in.Reason)
	})
}

func noteOf(n *string) string {
	if n == nil {
		return ""
	}
	return *n
}

func (s *service) handleReject(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminCommand(w, r, func(id uuid.UUID) (AdminRestaurant, error) {
		in, err := httpx.DecodeJSON[reasonCodeBody](w, r, 4<<10)
		if err != nil {
			return AdminRestaurant{}, err
		}
		return s.Reject(r.Context(), p, id, in.ReasonCode, noteOf(in.Note))
	})
}

func (s *service) handleSuspend(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminCommand(w, r, func(id uuid.UUID) (AdminRestaurant, error) {
		in, err := httpx.DecodeJSON[reasonCodeBody](w, r, 4<<10)
		if err != nil {
			return AdminRestaurant{}, err
		}
		return s.Suspend(r.Context(), p, id, in.ReasonCode, noteOf(in.Note))
	})
}

func (s *service) handleReinstate(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.adminCommand(w, r, func(id uuid.UUID) (AdminRestaurant, error) {
		in, err := httpx.DecodeJSON[reasonBody](w, r, 4<<10)
		if err != nil {
			return AdminRestaurant{}, err
		}
		return s.Reinstate(r.Context(), p, id, in.Reason)
	})
}
