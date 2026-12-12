// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

func (s *service) registerKYCRoutes(mux *httpx.Mux) {
	mux.Handle("POST /api/v1/partner/restaurant-applications/{restaurantId}/documents", partnerOnly(s.handleAttachKYC))
	mux.Handle("GET /api/v1/partner/restaurant-applications/{restaurantId}/documents", partnerOnly(s.handlePartnerKYC))
	// Finance may view bank proof, so the view route admits finance too; the service checks the
	// document type.
	viewers := []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminFinance}
	mux.Handle("GET /api/v1/admin/kyc/{id}/view", adminWith(viewers, s.handleViewKYC))
	mux.Handle("POST /api/v1/admin/kyc/{id}/decision", adminOnly(s.handleDecideKYC))
}

// adminWith is adminOnly with an explicit role list.
func adminWith(roles []auth.Role, fn func(http.ResponseWriter, *http.Request, *auth.Principal)) http.HandlerFunc {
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

func (s *service) handleAttachKYC(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		in, err := httpx.DecodeJSON[KYCInput](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		d, err := s.AttachKYC(r.Context(), uid, rid, in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusCreated, d)
		return nil
	})
}

type kycListResponse struct {
	Items []KYCDocument `json:"items"`
}

func (s *service) handlePartnerKYC(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	withRestaurant(w, r, func(rid uuid.UUID) error {
		docs, err := s.PartnerKYC(r.Context(), uid, rid)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, kycListResponse{Items: docs})
		return nil
	})
}

func (s *service) handleViewKYC(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	id, err := pathID(r, "id", "Document")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	f, err := s.ViewKYC(r.Context(), p, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	defer func() { _ = f.Body.Close() }()
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	h.Set("Content-Disposition", "inline")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f.Body)
}

func (s *service) handleDecideKYC(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	err := func() error {
		id, err := pathID(r, "id", "Document")
		if err != nil {
			return err
		}
		in, err := httpx.DecodeJSON[KYCDecision](w, r, partnerMaxBody)
		if err != nil {
			return err
		}
		d, err := s.DecideKYC(r.Context(), p, id, in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, d)
		return nil
	}()
	if err != nil {
		httpx.Error(w, r, err)
	}
}
