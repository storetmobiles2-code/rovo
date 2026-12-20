package dispatch

import (
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

func (s *service) registerDocumentRoutes(mux *httpx.Mux) {
	mux.Handle("GET /api/v1/rider/documents", riderHost(s.handleMyDocuments))
	mux.Handle("POST /api/v1/rider/documents", riderHost(s.handleFileDocument))
	// Finance may view bank proof, so the view route admits finance too; the service checks the
	// document type.
	mux.Handle("GET /api/v1/admin/rider-documents/{id}/view", adminHost(viewRoles, s.handleViewDocument))
	mux.Handle("POST /api/v1/admin/rider-documents/{id}/decision", adminHost(opsRoles, s.handleDecideDocument))
	mux.Handle("POST /api/v1/admin/riders/{id}/request-changes", adminHost(opsRoles, s.handleRequestChanges))
}

func (s *service) handleMyDocuments(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	docs, err := s.MyDocuments(r.Context(), userID)
	respond(w, r, http.StatusOK, docs, 0, err)
}

func (s *service) handleFileDocument(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	in, err := httpx.DecodeJSON[DocumentInput](w, r, maxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	d, err := s.FileDocument(r.Context(), userID, in)
	respond(w, r, http.StatusCreated, d, 0, err)
}

func (s *service) handleViewDocument(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	id, err := pathID(r, "id", "Document")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	f, err := s.ViewDocument(r.Context(), p, id)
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

func (s *service) handleDecideDocument(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	id, err := pathID(r, "id", "Document")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	in, err := httpx.DecodeJSON[DocumentDecision](w, r, maxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	d, err := s.DecideDocument(r.Context(), p, id, in)
	respond(w, r, http.StatusOK, d, 0, err)
}

func (s *service) handleRequestChanges(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s.riderCommand(w, r, func(id uuid.UUID) (Rider, error) {
		in, err := httpx.DecodeJSON[reasonBody](w, r, maxBody)
		if err != nil {
			return Rider{}, err
		}
		return s.RequestChanges(r.Context(), p, id, in.Reason)
	})
}
