package geo

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

const (
	adminMaxBody = 8 << 10
	zoneMaxBody  = 256 << 10 // a 2,000-point polygon with a little room
)

func (s *service) registerAdminRoutes(mux *httpx.Mux) {
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request, *auth.Principal)) {
		mux.Handle(pattern, adminOnly(fn))
	}
	h("GET /api/v1/admin/cities", s.handleAdminCities)
	h("POST /api/v1/admin/cities", s.handleAdminCreateCity)
	h("PATCH /api/v1/admin/cities/{id}", s.handleAdminUpdateCity)
	h("GET /api/v1/admin/localities", s.handleAdminLocalities)
	h("POST /api/v1/admin/localities", s.handleAdminCreateLocality)
	h("PATCH /api/v1/admin/localities/{id}", s.handleAdminUpdateLocality)
	h("GET /api/v1/admin/zones", s.handleAdminZones)
	h("POST /api/v1/admin/zones", s.handleAdminCreateZone)
	h("PUT /api/v1/admin/zones/{id}", s.handleAdminUpdateZone)
	h("POST /api/v1/admin/zones/{id}/activate", s.zoneAction(func(r *http.Request, p *auth.Principal, id uuid.UUID, _ http.ResponseWriter) (AdminZone, error) {
		return s.AdminActivateZone(r.Context(), p, id)
	}))
	h("POST /api/v1/admin/zones/{id}/deactivate", s.zoneAction(func(r *http.Request, p *auth.Principal, id uuid.UUID, w http.ResponseWriter) (AdminZone, error) {
		in, err := httpx.DecodeJSON[struct {
			Reason string `json:"reason"`
		}](w, r, adminMaxBody)
		if err != nil {
			return AdminZone{}, err
		}
		return s.AdminDeactivateZone(r.Context(), p, id, in.Reason)
	}))
	h("POST /api/v1/admin/zones/{id}/pause", s.zoneAction(func(r *http.Request, p *auth.Principal, id uuid.UUID, w http.ResponseWriter) (AdminZone, error) {
		in, err := httpx.DecodeJSON[ZonePause](w, r, adminMaxBody)
		if err != nil {
			return AdminZone{}, err
		}
		return s.AdminPauseZone(r.Context(), p, id, in)
	}))
	h("POST /api/v1/admin/zones/{id}/resume", s.zoneAction(func(r *http.Request, p *auth.Principal, id uuid.UUID, _ http.ResponseWriter) (AdminZone, error) {
		return s.AdminResumeZone(r.Context(), p, id)
	}))
}

// adminOnly serves a route on the admin host to ops and super admins.
func adminOnly(fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		httpx.Require(geoAdminRoles...)(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, httpx.Principal(r))
		})(w, r)
	}
}

type listResponse[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// ifMatch reads a required If-Match header of the form "v<version>" (W/ prefix allowed).
func ifMatch(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, apperr.PreconditionRequired()
	}
	raw = strings.Trim(strings.TrimPrefix(raw, "W/"), `"`)
	n, err := strconv.Atoi(strings.TrimPrefix(raw, "v"))
	if err != nil || n < 1 {
		return 0, apperr.BadRequest(apperr.CodeValidationFailed, `If-Match must look like "v3".`)
	}
	return n, nil
}

func writeVersioned(w http.ResponseWriter, status, version int, body any) {
	w.Header().Set("ETag", `"v`+strconv.Itoa(version)+`"`)
	httpx.JSON(w, status, body)
}

func pathUUID(r *http.Request, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, apperr.NotFound(what + " not found.")
	}
	return id, nil
}

func cityQuery(r *http.Request) (uuid.UUID, error) {
	raw := r.URL.Query().Get("cityId")
	if raw == "" {
		return uuid.Nil, apperr.Validation(field("cityId", "REQUIRED", "is required"))
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, apperr.Validation(field("cityId", "INVALID_UUID", "must be a UUID"))
	}
	return id, nil
}

func (s *service) handleAdminCities(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	items, err := s.AdminCities(r.Context(), p)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, listResponse[AdminCity]{Items: items})
}

func (s *service) handleAdminCreateCity(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	in, err := httpx.DecodeJSON[CityCreate](w, r, adminMaxBody)
	if err == nil {
		var c AdminCity
		if c, err = s.AdminCreateCity(r.Context(), p, in); err == nil {
			writeVersioned(w, http.StatusCreated, c.Version, c)
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminUpdateCity(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	err := func() error {
		id, err := pathUUID(r, "City")
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[CityPatch](w, r, adminMaxBody)
		if err != nil {
			return err
		}
		c, err := s.AdminUpdateCity(r.Context(), p, id, v, in)
		if err != nil {
			return err
		}
		writeVersioned(w, http.StatusOK, c.Version, c)
		return nil
	}()
	if err != nil {
		httpx.Error(w, r, err)
	}
}

func (s *service) handleAdminLocalities(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	cityID, err := cityQuery(r)
	if err == nil {
		var items []AdminLocality
		if items, err = s.AdminLocalities(r.Context(), p, cityID, r.URL.Query().Get("q")); err == nil {
			httpx.JSON(w, http.StatusOK, listResponse[AdminLocality]{Items: items})
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminCreateLocality(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	in, err := httpx.DecodeJSON[LocalityInput](w, r, adminMaxBody)
	if err == nil {
		var l AdminLocality
		if l, err = s.AdminCreateLocality(r.Context(), p, in); err == nil {
			writeVersioned(w, http.StatusCreated, l.Version, l)
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminUpdateLocality(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	err := func() error {
		id, err := pathUUID(r, "Locality")
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[LocalityInput](w, r, adminMaxBody)
		if err != nil {
			return err
		}
		l, err := s.AdminUpdateLocality(r.Context(), p, id, v, in)
		if err != nil {
			return err
		}
		writeVersioned(w, http.StatusOK, l.Version, l)
		return nil
	}()
	if err != nil {
		httpx.Error(w, r, err)
	}
}

func (s *service) handleAdminZones(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	cityID, err := cityQuery(r)
	if err == nil {
		var items []AdminZone
		if items, err = s.AdminZones(r.Context(), p, cityID); err == nil {
			httpx.JSON(w, http.StatusOK, listResponse[AdminZone]{Items: items})
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminCreateZone(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	in, err := httpx.DecodeJSON[ZoneInput](w, r, zoneMaxBody)
	if err == nil {
		var z AdminZone
		if z, err = s.AdminCreateZone(r.Context(), p, in); err == nil {
			writeVersioned(w, http.StatusCreated, z.Version, z)
			return
		}
	}
	httpx.Error(w, r, err)
}

func (s *service) handleAdminUpdateZone(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	err := func() error {
		id, err := pathUUID(r, "Zone")
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[ZoneInput](w, r, zoneMaxBody)
		if err != nil {
			return err
		}
		z, err := s.AdminUpdateZone(r.Context(), p, id, v, in)
		if err != nil {
			return err
		}
		writeVersioned(w, http.StatusOK, z.Version, z)
		return nil
	}()
	if err != nil {
		httpx.Error(w, r, err)
	}
}

func (s *service) zoneAction(run func(r *http.Request, p *auth.Principal, id uuid.UUID, w http.ResponseWriter) (AdminZone, error)) func(http.ResponseWriter, *http.Request, *auth.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		id, err := pathUUID(r, "Zone")
		if err == nil {
			var z AdminZone
			if z, err = run(r, p, id, w); err == nil {
				writeVersioned(w, http.StatusOK, z.Version, z)
				return
			}
		}
		httpx.Error(w, r, err)
	}
}
