package ordering

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

const (
	maxBody      = 4 << 10
	pageSize     = 20
	commandSpace = "rovo/ordering/command"
)

// commandNS turns an Idempotency-Key into the command id stored with the history row, so a
// retried command is recognised whatever form the key takes (doc 13 §7.2).
var commandNS = uuid.NewSHA1(uuid.NameSpaceURL, []byte(commandSpace))

func (s *service) registerRoutes(mux *httpx.Mux, _ *app.Deps) {
	c := func(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
		return audience(auth.AudienceCustomer, fn)
	}
	mux.Handle("POST /api/v1/orders", c(s.handlePlace))
	mux.Handle("GET /api/v1/orders", c(s.handleList))
	mux.Handle("GET /api/v1/orders/{orderId}", c(s.handleGet))
	mux.Handle("POST /api/v1/orders/{orderId}/cancel", c(s.handleCancel))

	p := func(fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
		return audience(auth.AudienceRestaurant, fn)
	}
	const base = "/api/v1/partner/restaurants/{restaurantId}/orders"
	mux.Handle("GET "+base, p(s.handlePartnerList))
	mux.Handle("GET "+base+"/{orderId}", p(s.handlePartnerGet))
	mux.Handle("POST "+base+"/{orderId}/ack", p(s.handleAck))
	mux.Handle("POST "+base+"/{orderId}/accept", p(s.handleAccept))
	mux.Handle("POST "+base+"/{orderId}/reject", p(s.handleReject))
	mux.Handle("POST "+base+"/{orderId}/start-preparing", p(s.handleStartPreparing))
	mux.Handle("POST "+base+"/{orderId}/ready", p(s.handleReady))
	s.registerAdminRoutes(mux)
}

// audience serves a route on one app's host to a signed-in user. Other hosts get 404 so the
// routes stay invisible there.
func audience(a auth.Audience, fn func(http.ResponseWriter, *http.Request, uuid.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != a {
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

func idempotencyKey(r *http.Request) (string, error) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		return "", apperr.BadRequest(apperr.CodeIdempotencyKeyRequired,
			"An Idempotency-Key header of 8 to 128 characters is required.")
	}
	return key, nil
}

func commandID(r *http.Request) (uuid.UUID, error) {
	key, err := idempotencyKey(r)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.NewSHA1(commandNS, []byte(key)), nil
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, apperr.BadRequest(apperr.CodeBodyTooLarge, "Request body is too large.")
	}
	return raw, nil
}

// decode parses a body strictly, as httpx.DecodeJSON does, from bytes already read.
func decode[T any](raw []byte) (T, error) {
	var v T
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, apperr.Validation(apperr.FieldError{Field: "body", Code: "INVALID_JSON", Detail: "malformed or unknown fields"})
	}
	return v, nil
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

// ifMatch reads an optional If-Match ("v3"); 0 when absent.
func ifMatch(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, nil
	}
	raw = strings.Trim(strings.TrimPrefix(raw, "W/"), `"`)
	n, err := strconv.Atoi(strings.TrimPrefix(raw, "v"))
	if err != nil || n < 1 {
		return 0, apperr.BadRequest(apperr.CodeValidationFailed, `If-Match must look like "v3".`)
	}
	return n, nil
}

func (s *service) encodeCursor(offset int) *string {
	if offset == 0 {
		return nil
	}
	body := strconv.Itoa(offset)
	c := base64.RawURLEncoding.EncodeToString([]byte(body)) + "." + hex.EncodeToString(auth.MAC(s.cursorKey, []byte(body))[:8])
	return &c
}

func (s *service) decodeCursor(r *http.Request) (int, error) {
	cursor := r.URL.Query().Get("cursor")
	if cursor == "" {
		return 0, nil
	}
	bad := apperr.BadRequest(apperr.CodeInvalidCursor, "Cursor is not valid.")
	b64, sig, ok := strings.Cut(cursor, ".")
	if !ok {
		return 0, bad
	}
	body, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return 0, bad
	}
	got, err := hex.DecodeString(sig)
	if err != nil || !auth.EqualMAC(got, auth.MAC(s.cursorKey, body)[:8]) {
		return 0, bad
	}
	n, err := strconv.Atoi(string(body))
	if err != nil || n < 0 {
		return 0, bad
	}
	return n, nil
}

// ---- customer ----

type placeBody struct {
	QuoteID              string  `json:"quoteId"`
	CustomerNote         *string `json:"customerNote"`
	DeliveryInstructions *string `json:"deliveryInstructions"`
}

type placeResponse struct {
	Order   Order `json:"order"`
	Payment any   `json:"payment"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *service) handlePlace(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	key, err := idempotencyKey(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	body, err := decode[placeBody](raw)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	ctx := r.Context()
	principal := httpx.PrincipalID(httpx.Principal(r), "")
	hash := httpx.RequestHash(r.Method, "/api/v1/orders", raw)
	replay, err := s.deps.Idempotency.Begin(ctx, s.deps.Pool, principal, key, "createOrder", hash)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if replay != nil {
		w.Header().Set("Idempotent-Replayed", "true")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(replay.Status)
		_, _ = w.Write(replay.Body)
		return
	}
	var out []byte
	o, err := s.place(ctx, PlaceRequest{
		UserID: userID, QuoteID: body.QuoteID, CustomerNote: deref(body.CustomerNote),
		DeliveryInstructions: deref(body.DeliveryInstructions), Locale: geo.Locale(r),
		ClientApp: r.Header.Get("X-Rovo-Client"),
	}, func(tx pgx.Tx, o Order) error {
		var err error
		if out, err = json.Marshal(placeResponse{Order: o}); err != nil {
			return err
		}
		return s.deps.Idempotency.Complete(ctx, tx, principal, key,
			httpx.CompletedResponse{Status: http.StatusCreated, Body: out})
	})
	if err != nil {
		// A refused order releases its key, so the customer can review the bill and retry.
		_, _ = s.deps.Pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE principal_id = $1 AND key = $2
			AND status = 'IN_PROGRESS'`, principal, key)
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/orders/"+o.ID.String())
	setETag(w, o.Version)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(out)
}

type listResponse[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

func (s *service) handleList(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	offset, err := s.decodeCursor(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	past := false
	switch r.URL.Query().Get("status") {
	case "", "ACTIVE":
	case "PAST":
		past = true
	default:
		httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_ENUM",
			Detail: "must be ACTIVE or PAST"}))
		return
	}
	page, err := s.List(r.Context(), userID, past, offset, pageSize)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, listResponse[OrderSummary]{Items: page.Items, NextCursor: s.encodeCursor(page.NextOffset)})
}

func (s *service) handleGet(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	id, err := pathID(r, "orderId", "Order")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.getLocalized(r.Context(), userID, id, geo.Locale(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	setETag(w, o.Version)
	httpx.JSON(w, http.StatusOK, o)
}

type cancelBody struct {
	ReasonCode string  `json:"reasonCode"`
	Note       *string `json:"note"`
}

func (s *service) handleCancel(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	id, err := pathID(r, "orderId", "Order")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	cmd, err := commandID(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	body, err := decode[cancelBody](raw)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if len([]rune(deref(body.Note))) > 500 {
		httpx.Error(w, r, apperr.Validation(apperr.FieldError{Field: "note", Code: "TOO_LONG", Detail: "at most 500 characters"}))
		return
	}
	if _, err := s.Cancel(r.Context(), CancelRequest{UserID: userID, OrderID: id, CommandID: cmd,
		ReasonCode: body.ReasonCode, Note: deref(body.Note)}); err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.getLocalized(r.Context(), userID, id, geo.Locale(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	setETag(w, o.Version)
	httpx.JSON(w, http.StatusOK, o)
}

// ---- restaurant ----

func partnerIDs(r *http.Request) (restaurantID, orderID uuid.UUID, err error) {
	if restaurantID, err = pathID(r, "restaurantId", "Restaurant"); err != nil {
		return
	}
	orderID, err = pathID(r, "orderId", "Order")
	return
}

func (s *service) handlePartnerList(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	rid, err := pathID(r, "restaurantId", "Restaurant")
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	offset, err := s.decodeCursor(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	page, err := s.PartnerList(r.Context(), userID, rid, r.URL.Query().Get("view"), offset, pageSize)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if page.Items == nil {
		page.Items = []PartnerOrder{}
	}
	httpx.JSON(w, http.StatusOK, listResponse[PartnerOrder]{Items: page.Items, NextCursor: s.encodeCursor(page.NextOffset)})
}

func (s *service) handlePartnerGet(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	rid, oid, err := partnerIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.PartnerGet(r.Context(), userID, rid, oid)
	writePartner(w, r, o, err)
}

func writePartner(w http.ResponseWriter, r *http.Request, o PartnerOrder, err error) {
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	setETag(w, o.Version)
	httpx.JSON(w, http.StatusOK, o)
}

func (s *service) handleAck(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	rid, oid, err := partnerIDs(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := s.Ack(r.Context(), userID, rid, oid); err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// partnerCmd reads what every outlet command carries: the ids, the Idempotency-Key and If-Match.
func partnerCmd(r *http.Request, userID uuid.UUID) (Command, error) {
	rid, oid, err := partnerIDs(r)
	if err != nil {
		return Command{}, err
	}
	cid, err := commandID(r)
	if err != nil {
		return Command{}, err
	}
	v, err := ifMatch(r)
	if err != nil {
		return Command{}, err
	}
	return Command{UserID: userID, RestaurantID: rid, OrderID: oid, CommandID: cid, Version: v}, nil
}

type acceptBody struct {
	PrepTimeMinutes int `json:"prepTimeMinutes"`
}

func (s *service) handleAccept(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	cmd, err := partnerCmd(r, userID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	body, err := decode[acceptBody](raw)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.Accept(r.Context(), cmd, body.PrepTimeMinutes)
	writePartner(w, r, o, err)
}

type rejectBody struct {
	ReasonCode        string      `json:"reasonCode"`
	OutOfStockItemIDs []uuid.UUID `json:"outOfStockItemIds"`
	PauseMinutes      *int        `json:"pauseMinutes"`
}

func (s *service) handleReject(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	cmd, err := partnerCmd(r, userID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	body, err := decode[rejectBody](raw)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.Reject(r.Context(), cmd, RejectInput(body))
	writePartner(w, r, o, err)
}

func (s *service) handleStartPreparing(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	cmd, err := partnerCmd(r, userID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.StartPreparing(r.Context(), cmd)
	writePartner(w, r, o, err)
}

func (s *service) handleReady(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	cmd, err := partnerCmd(r, userID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	o, err := s.MarkReady(r.Context(), cmd)
	writePartner(w, r, o, err)
}
