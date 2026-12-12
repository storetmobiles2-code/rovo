// SPDX-License-Identifier: Apache-2.0

package users

import (
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// Upload routes (11 §2.3, 12 §6.2). /uploads serves the member app hosts; /kyc/uploads serves
// the two partner hosts. Admins never upload here, and other hosts get 404.

// KYC document types a partner may upload, per host. Aadhaar is never collected (R38, E04-S02).
var kycDocTypes = map[auth.Audience][]string{
	auth.AudienceRestaurant: {"FSSAI_LICENSE", "GST_CERTIFICATE", "PAN_CARD", "BANK_PROOF", "SHOP_ESTABLISHMENT",
		"OWNER_ID_PROOF", "TRADE_LICENSE", "MENU_CARD", "OUTLET_PHOTO"},
	auth.AudienceRider: {"DRIVING_LICENSE", "VEHICLE_RC", "PAN_CARD", "OTHER_OVD", "BANK_PROOF", "SELFIE",
		"VEHICLE_INSURANCE", "POLICE_VERIFICATION"},
}

// Outlet images only make sense on the restaurant host.
var restaurantImagePurposes = []files.Purpose{files.PurposeMenuImage, files.PurposeRestaurantLogo, files.PurposeRestaurantCover}

const uploadMaxBody = 4 << 10

func (s *service) registerUploadRoutes(mux *httpx.Mux) {
	members := []auth.Audience{auth.AudienceCustomer, auth.AudienceRestaurant, auth.AudienceRider}
	partners := []auth.Audience{auth.AudienceRestaurant, auth.AudienceRider}
	mux.Handle("POST /api/v1/uploads", onHosts(members, s.handleInitUpload))
	mux.Handle("POST /api/v1/uploads/{id}/complete", onHosts(members, s.handleCompleteUpload))
	mux.Handle("POST /api/v1/kyc/uploads", onHosts(partners, s.handleInitKYCUpload))
}

// onHosts serves h to a signed-in principal on the listed audiences and 404s everywhere else.
func onHosts(audiences []auth.Audience, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(audiences, httpx.AudienceFrom(r.Context())) {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.RequireAuth(h)(w, r)
	}
}

type initUploadRequest struct {
	Purpose     string  `json:"purpose"`
	ContentType string  `json:"contentType"`
	SizeBytes   int64   `json:"sizeBytes"`
	SHA256      *string `json:"sha256"`
}

func (s *service) handleInitUpload(w http.ResponseWriter, r *http.Request) {
	in, err := httpx.DecodeJSON[initUploadRequest](w, r, uploadMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	purpose := files.Purpose(in.Purpose)
	if purpose == files.PurposeKYCDoc {
		httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "purpose", Code: "USE_KYC_UPLOADS",
			Detail: "upload KYC documents with POST /kyc/uploads"}))
		return
	}
	if slices.Contains(restaurantImagePurposes, purpose) && httpx.AudienceFrom(r.Context()) != auth.AudienceRestaurant {
		httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "purpose", Code: "NOT_ALLOWED",
			Detail: "outlet images are uploaded from the restaurant app"}))
		return
	}
	s.initUpload(w, r, files.InitInput{Purpose: purpose, ContentType: in.ContentType, SizeBytes: in.SizeBytes, SHA256: in.SHA256})
}

type initKYCUploadRequest struct {
	DocType     string  `json:"docType"`
	ContentType string  `json:"contentType"`
	SizeBytes   int64   `json:"sizeBytes"`
	SHA256      *string `json:"sha256"`
}

func (s *service) handleInitKYCUpload(w http.ResponseWriter, r *http.Request) {
	in, err := httpx.DecodeJSON[initKYCUploadRequest](w, r, uploadMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if !slices.Contains(kycDocTypes[httpx.AudienceFrom(r.Context())], in.DocType) {
		httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "docType", Code: "INVALID_VALUE",
			Detail: "not a KYC document type for this app"}))
		return
	}
	s.initUpload(w, r, files.InitInput{Purpose: files.PurposeKYCDoc, ContentType: in.ContentType, SizeBytes: in.SizeBytes, SHA256: in.SHA256})
}

func (s *service) initUpload(w http.ResponseWriter, r *http.Request, in files.InitInput) {
	up, err := files.New(s.deps).Init(r.Context(), httpx.Principal(r).UserID, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, up)
}

func (s *service) handleCompleteUpload(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, r, apperr.NotFound("File not found."))
		return
	}
	f, err := files.New(s.deps).Complete(r.Context(), httpx.Principal(r).UserID, id)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, f)
}
