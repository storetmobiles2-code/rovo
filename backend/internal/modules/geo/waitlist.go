package geo

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// Waitlist budget per member, or per client IP for guests (doc 11 §1.10). Mobile carriers put many
// phones behind one IP, so the guest budget leaves room for neighbours.
const (
	waitlistRateLimit  = 20
	waitlistRateWindow = time.Hour
	waitlistMaxBody    = 4 << 10
	// waitlistNearM treats a second sign-up this close to a waiting one, by the same person, as
	// the same request.
	waitlistNearM = 500
)

var (
	waitlistPhoneRe = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
	waitlistPinRe   = regexp.MustCompile(`^[1-9][0-9]{5}$`)
)

// WaitlistRequest is the joinWaitlist body.
type WaitlistRequest struct {
	Location      *pgeo.Point `json:"location"`
	Phone         *string     `json:"phone"`
	PinCode       *string     `json:"pinCode"`
	LocalityID    *uuid.UUID  `json:"localityId"`
	NoticeVersion string      `json:"noticeVersion"`
	CaptchaToken  *string     `json:"captchaToken"`
}

// JoinWaitlist records a "tell me when you deliver here" sign-up (C-04, CUS-ADDR-003). A guest
// gives a phone number; a signed-in member is reached through their account. Signing up again
// near a pin the same person is already waiting on changes nothing.
func (s *service) JoinWaitlist(ctx context.Context, q db.Querier, userID uuid.UUID, req WaitlistRequest) error {
	var fields []apperr.FieldError
	bad := func(field, code, detail string) {
		fields = append(fields, apperr.FieldError{Field: field, Code: code, Detail: detail})
	}
	phone := trimmedPtr(req.Phone)
	pin := trimmedPtr(req.PinCode)
	notice := strings.TrimSpace(req.NoticeVersion)
	if req.Location == nil {
		bad("location", "REQUIRED", "is required")
	}
	switch {
	case notice == "":
		bad("noticeVersion", "REQUIRED", "agree to the notice first")
	case len(notice) > 40:
		bad("noticeVersion", "TOO_LONG", "is too long")
	}
	switch {
	case phone == nil && userID == uuid.Nil:
		bad("phone", "REQUIRED", "is required")
	case phone != nil && !waitlistPhoneRe.MatchString(*phone):
		bad("phone", "INVALID_FORMAT", "must be an Indian mobile number in +91 format")
	}
	if pin != nil && !waitlistPinRe.MatchString(*pin) {
		bad("pinCode", "INVALID_FORMAT", "must be a 6-digit PIN code")
	}
	if len(fields) > 0 {
		return apperr.Validation(fields...)
	}
	if !req.Location.Valid() {
		return apperr.BadRequest(apperr.CodeInvalidLocation, "Location is not valid.")
	}
	p := *req.Location

	if req.LocalityID != nil {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM localities WHERE id = $1)`, *req.LocalityID).
			Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Validation(apperr.FieldError{Field: "localityId", Code: "INVALID_VALUE", Detail: "is not a known locality"})
		}
	}
	cov, err := s.Resolve(ctx, p)
	if err != nil {
		return err
	}

	var exists bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM waitlist WHERE status = 'WAITING'
			AND ((user_id = $1 AND $1 <> '00000000-0000-0000-0000-000000000000'::uuid) OR phone_e164 = $2)
			AND ST_DWithin(location, ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography, $5))`,
		userID, phone, p.Lng, p.Lat, waitlistNearM).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	var user *uuid.UUID
	if userID != uuid.Nil {
		user = &userID
	}
	_, err = q.Exec(ctx, `INSERT INTO waitlist (id, city_id, user_id, phone_e164, location, locality_id, pin_code,
			consent_notice_version)
		VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($5, $6), 4326)::geography, $7, $8, $9)`,
		uuid.Must(uuid.NewV7()), nullUUID(cov.CityID), user, phone, p.Lng, p.Lat, req.LocalityID, pin, notice)
	return err
}

func trimmedPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// waitlistBucket names the caller's rate-limit bucket: the member, or an HMAC of a guest's IP so
// the limiter table holds no raw addresses.
func (s *service) waitlistBucket(r *http.Request) string {
	if p := httpx.Principal(r); p != nil && p.UserID != uuid.Nil {
		return "waitlist:u:" + p.UserID.String()
	}
	return "waitlist:ip:" + s.ipTag(r)
}

func (s *service) ipTag(r *http.Request) string {
	return hex.EncodeToString(auth.MAC(s.limKey, []byte(httpx.ClientIP(r)))[:16])
}

// waitlistCreated is the body a sign-up returns, and replays for a repeated Idempotency-Key.
var waitlistCreated = json.RawMessage(`{"status":"WAITING"}`)

func (s *service) handleJoinWaitlist(w http.ResponseWriter, r *http.Request) {
	// The waitlist is offered on the customer app only.
	if httpx.AudienceFrom(r.Context()) != auth.AudienceCustomer {
		httpx.Error(w, r, apperr.NotFound("Not found."))
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 128 {
		httpx.Error(w, r, apperr.BadRequest(apperr.CodeIdempotencyKeyRequired,
			"An Idempotency-Key header of 8 to 128 characters is required."))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, waitlistMaxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.Error(w, r, apperr.BadRequest(apperr.CodeBodyTooLarge, "Request body is too large."))
		return
	}
	req, err := decodeWaitlist(raw)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	var userID uuid.UUID
	p := httpx.Principal(r)
	if p != nil {
		userID = p.UserID
	}
	principal := httpx.PrincipalID(p, s.ipTag(r))
	hash := httpx.RequestHash(r.Method, "/api/v1/public/waitlist", raw)
	ctx := r.Context()

	replay, err := s.deps.Idempotency.Begin(ctx, s.deps.Pool, principal, key, "joinWaitlist", hash)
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
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if err := s.JoinWaitlist(ctx, tx, userID, req); err != nil {
			return err
		}
		return s.deps.Idempotency.Complete(ctx, tx, principal, key,
			httpx.CompletedResponse{Status: http.StatusCreated, Body: waitlistCreated})
	})
	if err != nil {
		// A refused request releases its key, so the customer can correct it and retry.
		_, _ = s.deps.Pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE principal_id = $1 AND key = $2
			AND status = 'IN_PROGRESS'`, principal, key)
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(waitlistCreated)
}

// decodeWaitlist parses the body strictly, as httpx.DecodeJSON does, from bytes already read so
// they can also be hashed for the idempotency check.
func decodeWaitlist(raw []byte) (WaitlistRequest, error) {
	var req WaitlistRequest
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, apperr.Validation(apperr.FieldError{Field: "body", Code: "INVALID_JSON", Detail: "malformed or unknown fields"}).
			Wrap(err)
	}
	if dec.More() {
		return req, apperr.Validation(apperr.FieldError{Field: "body", Code: "TRAILING_DATA", Detail: "unexpected trailing JSON"})
	}
	return req, nil
}
