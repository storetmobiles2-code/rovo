package catalog

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

func (s *service) registerPartnerRoutes(mux *httpx.Mux) {
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request, uuid.UUID)) {
		mux.Handle(pattern, partnerOnly(fn))
	}
	h("POST /api/v1/partner/restaurant-applications", s.handleCreateApplication)
	h("PATCH /api/v1/partner/restaurant-applications/{restaurantId}", s.handleUpdateApplication)
	h("POST /api/v1/partner/restaurant-applications/{restaurantId}/agreement-otp", s.handleAgreementOTP)
	h("POST /api/v1/partner/restaurant-applications/{restaurantId}/submit", s.handleSubmitApplication)
	h("GET /api/v1/partner/restaurants", s.handleMyRestaurants)
	h("GET /api/v1/partner/restaurants/{restaurantId}", s.handleMyRestaurant)
	h("PATCH /api/v1/partner/restaurants/{restaurantId}", s.handleUpdateProfile)
	h("PUT /api/v1/partner/restaurants/{restaurantId}/operating-hours", s.handleSetHours)
	h("POST /api/v1/partner/restaurants/{restaurantId}/open", s.handleOpen)
	h("POST /api/v1/partner/restaurants/{restaurantId}/close", s.handleClose)
	h("POST /api/v1/partner/restaurants/{restaurantId}/pause", s.handlePause)
	h("POST /api/v1/partner/restaurants/{restaurantId}/resume", s.handleResume)
	h("GET /api/v1/partner/restaurants/{restaurantId}/menu", s.handlePartnerMenu)
	h("POST /api/v1/partner/restaurants/{restaurantId}/menu-categories", s.handleCreateCategory)
	h("PATCH /api/v1/partner/restaurants/{restaurantId}/menu-categories/{id}", s.handleUpdateCategory)
	h("POST /api/v1/partner/restaurants/{restaurantId}/menu-items", s.handleCreateItem)
	h("PATCH /api/v1/partner/restaurants/{restaurantId}/menu-items/{id}", s.handleUpdateItem)
	h("DELETE /api/v1/partner/restaurants/{restaurantId}/menu-items/{id}", s.handleArchiveItem)
	h("POST /api/v1/partner/restaurants/{restaurantId}/menu-items/{id}/availability", s.handleAvailability)
	h("POST /api/v1/partner/restaurants/{restaurantId}/addon-groups", s.handleCreateAddonGroup)
}

// partnerOnly serves a route on the restaurant host to a signed-in member, passing the user id.
// Other hosts get 404 so partner routes stay invisible there.
func partnerOnly(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceRestaurant {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		p := httpx.Principal(r)
		if p == nil {
			httpx.Error(w, r, apperr.Unauthenticated(apperr.CodeUnauthenticated, "Authentication required."))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fn(w, r, p.UserID)
	}
}

const partnerMaxBody = 32 << 10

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

func setETag(w http.ResponseWriter, version int) {
	w.Header().Set("ETag", `"v`+strconv.Itoa(version)+`"`)
}

func pathID(r *http.Request, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, apperr.NotFound(what + " not found.")
	}
	return id, nil
}

// withRestaurant parses {restaurantId} and calls fn, writing any error.
func withRestaurant(w http.ResponseWriter, r *http.Request, fn func(rid uuid.UUID) error) {
	rid, err := pathID(r, "restaurantId", "Restaurant")
	if err == nil {
		err = fn(rid)
	}
	if err != nil {
		httpx.Error(w, r, err)
	}
}

func writePartner(w http.ResponseWriter, status int, p PartnerRestaurant) {
	setETag(w, p.Version)
	httpx.JSON(w, status, p)
}

func (s *service) handleCreateApplication(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	in, err := httpx.DecodeJSON[ApplicationInput](w, r, partnerMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := s.CreateApplication(r.Context(), uid, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	setETag(w, out.Restaurant.Version)
	httpx.JSON(w, http.StatusCreated, out)
}

func (s *service) handleUpdateApplication(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[ApplicationPatch](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		p, err := s.UpdateApplication(r.Context(), uid, rid, v, in)
		if err != nil {
			return err
		}
		writePartner(w, http.StatusOK, p)
		return nil
	})
}

type agreementOTPResponse struct {
	ChallengeID        uuid.UUID `json:"challengeId"`
	ExpiresAt          time.Time `json:"expiresAt"`
	ResendAfterSeconds int       `json:"resendAfterSeconds"`
	AgreementVersion   string    `json:"agreementVersion"`
}

func (s *service) handleAgreementOTP(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		ch, err := s.StartAgreementOTP(r.Context(), uid, rid, httpx.ClientIP(r))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusAccepted, agreementOTPResponse{ChallengeID: ch.ID, ExpiresAt: ch.ExpiresAt,
			ResendAfterSeconds: ch.ResendAfterSeconds, AgreementVersion: PartnerAgreementVersion})
		return nil
	})
}

func (s *service) handleSubmitApplication(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[SubmitInput](w, r, 4<<10)
		if err != nil {
			return err
		}
		status, err := s.SubmitApplication(r.Context(), uid, rid, in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": status})
		return nil
	})
}

func (s *service) handleMyRestaurants(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	out, err := s.MyRestaurants(r.Context(), uid)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *service) handleMyRestaurant(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		p, err := s.PartnerRestaurant(r.Context(), uid, rid)
		if err != nil {
			return err
		}
		writePartner(w, http.StatusOK, p)
		return nil
	})
}

func (s *service) handleUpdateProfile(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[ProfilePatch](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		p, err := s.UpdateProfile(r.Context(), uid, rid, v, in)
		if err != nil {
			return err
		}
		writePartner(w, http.StatusOK, p)
		return nil
	})
}

type hoursBody struct {
	Week []DaySlots `json:"week"`
}

func (s *service) handleSetHours(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[hoursBody](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		if in.Week == nil {
			return fieldErr("week", "REQUIRED", "send the whole week")
		}
		p, err := s.SetHours(r.Context(), uid, rid, v, in.Week)
		if err != nil {
			return err
		}
		writePartner(w, http.StatusOK, p)
		return nil
	})
}

func (s *service) stateResponse(w http.ResponseWriter, r *http.Request, uid, rid uuid.UUID) error {
	p, err := s.PartnerRestaurant(r.Context(), uid, rid)
	if err != nil {
		return err
	}
	writePartner(w, http.StatusOK, p)
	return nil
}

func (s *service) handleOpen(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		if err := s.Open(r.Context(), uid, rid); err != nil {
			return err
		}
		return s.stateResponse(w, r, uid, rid)
	})
}

func (s *service) handleClose(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		if err := s.Close(r.Context(), uid, rid); err != nil {
			return err
		}
		return s.stateResponse(w, r, uid, rid)
	})
}

type pauseBody struct {
	DurationMinutes *int   `json:"durationMinutes"`
	ReasonCode      string `json:"reasonCode"`
}

func (s *service) handlePause(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[pauseBody](w, r, 4<<10)
		if err != nil {
			return err
		}
		until, err := s.Pause(r.Context(), uid, rid, in.DurationMinutes, in.ReasonCode)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]*time.Time{"pausedUntil": until})
		return nil
	})
}

func (s *service) handleResume(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		if err := s.Resume(r.Context(), uid, rid); err != nil {
			return err
		}
		return s.stateResponse(w, r, uid, rid)
	})
}

func (s *service) handlePartnerMenu(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		m, err := s.PartnerMenu(r.Context(), uid, rid)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, m)
		return nil
	})
}

func (s *service) handleCreateCategory(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[CategoryInput](w, r, 8<<10)
		if err != nil {
			return err
		}
		c, err := s.CreateCategory(r.Context(), uid, rid, in)
		if err != nil {
			return err
		}
		setETag(w, c.Version)
		httpx.JSON(w, http.StatusCreated, c)
		return nil
	})
}

func (s *service) handleUpdateCategory(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		id, err := pathID(r, "id", "Menu category")
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[CategoryPatch](w, r, 8<<10)
		if err != nil {
			return err
		}
		c, err := s.UpdateCategory(r.Context(), uid, rid, id, v, in)
		if err != nil {
			return err
		}
		setETag(w, c.Version)
		httpx.JSON(w, http.StatusOK, c)
		return nil
	})
}

func (s *service) handleCreateItem(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[ItemInput](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		it, err := s.CreateItem(r.Context(), uid, rid, in)
		if err != nil {
			return err
		}
		setETag(w, it.Version)
		httpx.JSON(w, http.StatusCreated, it)
		return nil
	})
}

func (s *service) handleUpdateItem(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		id, err := pathID(r, "id", "Menu item")
		if err != nil {
			return err
		}
		v, err := ifMatch(r)
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[ItemInput](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		it, err := s.UpdateItem(r.Context(), uid, rid, id, v, in)
		if err != nil {
			return err
		}
		setETag(w, it.Version)
		httpx.JSON(w, http.StatusOK, it)
		return nil
	})
}

func (s *service) handleArchiveItem(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		id, err := pathID(r, "id", "Menu item")
		if err != nil {
			return err
		}
		if err := s.ArchiveItem(r.Context(), uid, rid, id); err != nil {
			return err
		}
		httpx.NoContent(w)
		return nil
	})
}

func (s *service) handleAvailability(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		id, err := pathID(r, "id", "Menu item")
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[AvailabilityInput](w, r, 4<<10)
		if err != nil {
			return err
		}
		if err := s.SetAvailability(r.Context(), uid, rid, id, in); err != nil {
			return err
		}
		it, err := s.partnerItem(r.Context(), rid, id)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, it)
		return nil
	})
}

func (s *service) handleCreateAddonGroup(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[AddonGroupInput](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		g, err := s.CreateAddonGroup(r.Context(), uid, rid, in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusCreated, g)
		return nil
	})
}
