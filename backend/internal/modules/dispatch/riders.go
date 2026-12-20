package dispatch

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Riders (doc 06 §2, doc 10 §6): a signed-in person on the rider host applies with their vehicle,
// an emergency contact and the gig-worker registration fields, then submits for review. Ops
// approve, reject, suspend and reinstate from the admin app; approving grants the RIDER role and
// opens the rider's availability row. Submitting needs the required documents on file, and
// approving needs them approved (documents.go).

// Rider statuses.
const (
	RiderApplied          = "APPLIED"
	RiderUnderReview      = "UNDER_REVIEW"
	RiderChangesRequested = "CHANGES_REQUESTED"
	RiderActive           = "ACTIVE"
	RiderSuspended        = "SUSPENDED"
	RiderRejected         = "REJECTED"
)

// Availability states.
const (
	StateOffline    = "OFFLINE"
	StateAvailable  = "AVAILABLE"
	StateOnDelivery = "ON_DELIVERY"
)

// DefaultCashLimit is the COD cash a rider may hold before they must hand it in (doc 16, R6).
const DefaultCashLimit money.Paise = 200_000

var (
	vehicleTypes   = []string{"BICYCLE", "MOTORCYCLE", "SCOOTER", "EV_SCOOTER", "EV_CYCLE"}
	pedalVehicles  = []string{"BICYCLE", "EV_CYCLE"}
	genders        = []string{"FEMALE", "MALE", "TRANSGENDER", "UNDISCLOSED"}
	suspendReasons = []string{"SAFETY", "FRAUD", "CASH_NOT_DEPOSITED", "POLICY_VIOLATION", "DOCUMENTS_EXPIRED", "OTHER"}
	regNoPattern   = regexp.MustCompile(`^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{1,4}$`)
	phonePattern   = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)

	// opsRoles may review riders and assign deliveries.
	opsRoles  = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps}
	viewRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminFinance}

	errNotRider = apperr.NotFound("You have not applied to ride yet.")
)

// Rider is a rider's profile with their availability and cash. The rider sees their own; ops see
// any rider in their cities, with the person's name and phone.
type Rider struct {
	ID                  uuid.UUID        `json:"id"`
	UserID              uuid.UUID        `json:"userId"`
	CityID              uuid.UUID        `json:"cityId"`
	Status              string           `json:"status"`
	StatusReason        *string          `json:"statusReason"`
	VehicleType         string           `json:"vehicleType"`
	VehicleRegNo        *string          `json:"vehicleRegNo"`
	EmergencyContact    EmergencyContact `json:"emergencyContact"`
	LegalName           *string          `json:"legalName"`
	DateOfBirth         *string          `json:"dateOfBirth"`
	Gender              *string          `json:"gender"`
	ResidentialState    *string          `json:"residentialState"`
	ResidentialDistrict *string          `json:"residentialDistrict"`
	PortalWorkerIDLast4 *string          `json:"portalWorkerIdLast4"`
	CashLimit           money.Money      `json:"cashLimit"`
	ApprovedAt          *time.Time       `json:"approvedAt"`
	Version             int              `json:"version"`
	CreatedAt           time.Time        `json:"createdAt"`
	Availability        *Availability    `json:"availability"`
	Name                *string          `json:"name,omitempty"`
	Phone               *string          `json:"phone,omitempty"`
	Documents           *Documents       `json:"documents,omitempty"`
}

// EmergencyContact is who to call if something happens to the rider.
type EmergencyContact struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// Availability is a rider's live state.
type Availability struct {
	State               string      `json:"state"`
	OnlineSince         *time.Time  `json:"onlineSince"`
	LastLocation        *LatLng     `json:"lastLocation"`
	LastLocationAt      *time.Time  `json:"lastLocationAt"`
	ActiveDeliveryCount int         `json:"activeDeliveryCount"`
	CashInHand          money.Money `json:"cashInHand"`
	CODBlocked          bool        `json:"codBlocked"`
}

// LatLng is a WGS84 point.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func (p LatLng) valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180 && !(p.Lat == 0 && p.Lng == 0)
}

// Application is createRiderApplication's body.
type Application struct {
	CityID           uuid.UUID        `json:"cityId"`
	VehicleType      string           `json:"vehicleType"`
	VehicleRegNo     *string          `json:"vehicleRegNo"`
	EmergencyContact EmergencyContact `json:"emergencyContact"`
	AdultDeclaration bool             `json:"adultDeclaration"`
	GigRegistration  struct {
		LegalName           string  `json:"legalName"`
		DateOfBirth         string  `json:"dateOfBirth"`
		Gender              string  `json:"gender"`
		ResidentialState    string  `json:"residentialState"`
		ResidentialDistrict string  `json:"residentialDistrict"`
		PortalWorkerID      *string `json:"portalWorkerId"`
	} `json:"gigRegistration"`
}

const riderColumns = `r.id, r.user_id, r.city_id, r.status, r.status_reason, r.vehicle_type, r.vehicle_reg_no,
	coalesce(r.emergency_contact_name, ''), coalesce(r.emergency_contact_phone, ''), r.legal_name, r.date_of_birth,
	r.gender, r.residential_state, r.residential_district, r.ss_portal_id_last4, r.cash_limit_paise, r.approved_at,
	r.version, r.created_at,
	a.state, a.online_since, ST_Y(a.last_location::geometry), ST_X(a.last_location::geometry), a.last_location_at,
	a.active_delivery_count, a.cash_in_hand_paise, a.cod_blocked,
	u.full_name, u.phone_e164`

const riderFrom = ` FROM riders r
	LEFT JOIN rider_availability a ON a.rider_id = r.id
	JOIN users u ON u.id = r.user_id`

type scanner interface{ Scan(dest ...any) error }

func scanRider(row scanner) (Rider, error) {
	var (
		r          Rider
		dob        *time.Time
		limit      *int64
		state      *string
		online     *time.Time
		lat, lng   *float64
		locAt      *time.Time
		count      *int16
		cash       *int64
		codBlocked *bool
	)
	err := row.Scan(&r.ID, &r.UserID, &r.CityID, &r.Status, &r.StatusReason, &r.VehicleType, &r.VehicleRegNo,
		&r.EmergencyContact.Name, &r.EmergencyContact.Phone, &r.LegalName, &dob, &r.Gender, &r.ResidentialState,
		&r.ResidentialDistrict, &r.PortalWorkerIDLast4, &limit, &r.ApprovedAt, &r.Version, &r.CreatedAt,
		&state, &online, &lat, &lng, &locAt, &count, &cash, &codBlocked, &r.Name, &r.Phone)
	if err != nil {
		return r, err
	}
	if dob != nil {
		d := dob.Format(time.DateOnly)
		r.DateOfBirth = &d
	}
	r.CashLimit = money.INR(cashLimit(limit))
	if state != nil {
		a := &Availability{State: *state, OnlineSince: online, LastLocationAt: locAt,
			ActiveDeliveryCount: int(deref(count)), CashInHand: money.INR(money.Paise(deref(cash))), CODBlocked: deref(codBlocked)}
		if lat != nil && lng != nil {
			a.LastLocation = &LatLng{Lat: *lat, Lng: *lng}
		}
		r.Availability = a
	}
	return r, nil
}

func cashLimit(limit *int64) money.Paise {
	if limit == nil {
		return DefaultCashLimit
	}
	return money.Paise(*limit)
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (s *service) loadRider(ctx context.Context, q db.Querier, where string, arg any) (Rider, error) {
	r, err := scanRider(q.QueryRow(ctx, `SELECT `+riderColumns+riderFrom+` WHERE `+where, arg))
	if db.IsNoRows(err) {
		return r, errNotRider
	}
	return r, err
}

// riderOf loads the caller's own rider record.
func (s *service) riderOf(ctx context.Context, q db.Querier, userID uuid.UUID) (Rider, error) {
	r, err := s.loadRider(ctx, q, `r.user_id = $1`, userID)
	if err != nil {
		return r, err
	}
	r.Name, r.Phone = nil, nil
	return r, nil
}

// activeRiderOf loads the caller's rider record and requires it to be approved and not suspended.
// The rider host checks the record, not the token's role, so a newly approved rider can work
// without signing in again.
func (s *service) activeRiderOf(ctx context.Context, q db.Querier, userID uuid.UUID) (Rider, error) {
	r, err := s.riderOf(ctx, q, userID)
	if err != nil {
		return r, err
	}
	if r.Status != RiderActive {
		return r, apperr.Forbidden(apperr.CodeRiderNotEligible, "Your rider account is not active.").With("riderStatus", r.Status)
	}
	return r, nil
}

func fieldErr(field, code, detail string) error {
	return apperr.Validation(apperr.FieldError{Field: field, Code: code, Detail: detail})
}

func trimLen(field, v string, lo, hi int) (string, error) {
	v = strings.TrimSpace(v)
	if n := len([]rune(v)); n < lo || n > hi {
		return "", fieldErr(field, "OUT_OF_RANGE", "use "+strconv.Itoa(lo)+" to "+strconv.Itoa(hi)+" characters")
	}
	return v, nil
}

func (s *service) checkApplication(in Application) (Application, *string, error) {
	var err error
	if !slices.Contains(vehicleTypes, in.VehicleType) {
		return in, nil, fieldErr("vehicleType", "INVALID_ENUM", "must be one of "+strings.Join(vehicleTypes, ", "))
	}
	var reg *string
	if in.VehicleRegNo != nil {
		v := strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(*in.VehicleRegNo, "-", " ")), ""))
		if v != "" {
			if !regNoPattern.MatchString(v) {
				return in, nil, fieldErr("vehicleRegNo", "INVALID_FORMAT", "use the number on the plate, like TS07AB1234")
			}
			reg = &v
		}
	}
	if reg == nil && !slices.Contains(pedalVehicles, in.VehicleType) {
		return in, nil, fieldErr("vehicleRegNo", "REQUIRED", "a motor vehicle needs its registration number")
	}
	in.VehicleRegNo = reg
	if in.EmergencyContact.Name, err = trimLen("emergencyContact.name", in.EmergencyContact.Name, 2, 80); err != nil {
		return in, nil, err
	}
	if !phonePattern.MatchString(in.EmergencyContact.Phone) {
		return in, nil, fieldErr("emergencyContact.phone", "INVALID_FORMAT", "use an Indian mobile number like +919876543210")
	}
	if !in.AdultDeclaration {
		return in, nil, fieldErr("adultDeclaration", "REQUIRED", "riders must be 18 or older")
	}
	g := &in.GigRegistration
	if g.LegalName, err = trimLen("gigRegistration.legalName", g.LegalName, 2, 100); err != nil {
		return in, nil, err
	}
	dob, perr := time.Parse(time.DateOnly, g.DateOfBirth)
	if perr != nil {
		return in, nil, fieldErr("gigRegistration.dateOfBirth", "INVALID_FORMAT", "use YYYY-MM-DD")
	}
	if dob.AddDate(18, 0, 0).After(s.deps.Clock.Now()) {
		return in, nil, fieldErr("gigRegistration.dateOfBirth", "UNDERAGE", "riders must be 18 or older")
	}
	if !slices.Contains(genders, g.Gender) {
		return in, nil, fieldErr("gigRegistration.gender", "INVALID_ENUM", "must be one of "+strings.Join(genders, ", "))
	}
	if g.ResidentialState, err = trimLen("gigRegistration.residentialState", g.ResidentialState, 2, 60); err != nil {
		return in, nil, err
	}
	if g.ResidentialDistrict, err = trimLen("gigRegistration.residentialDistrict", g.ResidentialDistrict, 2, 60); err != nil {
		return in, nil, err
	}
	var portal *string
	if g.PortalWorkerID != nil {
		if v := strings.TrimSpace(*g.PortalWorkerID); v != "" {
			if len(v) < 4 || len(v) > 40 {
				return in, nil, fieldErr("gigRegistration.portalWorkerId", "OUT_OF_RANGE", "use 4 to 40 characters")
			}
			portal = &v
		}
	}
	return in, portal, nil
}

// Apply creates or updates the caller's rider application. An application that is with ops, or
// a rider who is already approved, cannot be changed here.
func (s *service) Apply(ctx context.Context, userID uuid.UUID, in Application) (Rider, bool, error) {
	in, portal, err := s.checkApplication(in)
	if err != nil {
		return Rider{}, false, err
	}
	var (
		out     Rider
		created bool
	)
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var live bool
		if err := tx.QueryRow(ctx, `SELECT status <> 'RETIRED' FROM cities WHERE id = $1`, in.CityID).Scan(&live); err != nil || !live {
			if err != nil && !db.IsNoRows(err) {
				return err
			}
			return fieldErr("cityId", "NOT_FOUND", "pick a city we serve")
		}
		var (
			id     uuid.UUID
			status string
		)
		err := tx.QueryRow(ctx, `SELECT id, status FROM riders WHERE user_id = $1 FOR UPDATE`, userID).Scan(&id, &status)
		switch {
		case db.IsNoRows(err):
			id, created = s.deps.IDs.NewID(), true
		case err != nil:
			return err
		case status != RiderApplied && status != RiderChangesRequested:
			return apperr.Conflict(apperr.CodeConflict, "Your application is "+humanStatus(status)+" and cannot be changed now.").
				With("riderStatus", status)
		}
		var (
			enc   []byte
			keyID *string
			last4 *string
		)
		if portal != nil {
			ct, kid, err := s.deps.Fields.Encrypt([]byte(*portal), id[:])
			if err != nil {
				return err
			}
			enc, keyID = ct, &kid
			l := (*portal)[len(*portal)-4:]
			last4 = &l
		}
		g := in.GigRegistration
		if created {
			_, err = tx.Exec(ctx, `INSERT INTO riders (id, user_id, city_id, status, vehicle_type, vehicle_reg_no,
				emergency_contact_name, emergency_contact_phone, legal_name, date_of_birth, gender, residential_state,
				residential_district, ss_portal_id_enc, ss_portal_id_last4, pii_key_id)
				VALUES ($1, $2, $3, 'APPLIED', $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
				id, userID, in.CityID, in.VehicleType, in.VehicleRegNo, in.EmergencyContact.Name, in.EmergencyContact.Phone,
				g.LegalName, g.DateOfBirth, g.Gender, g.ResidentialState, g.ResidentialDistrict, enc, last4, keyID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE riders SET city_id = $2, vehicle_type = $3, vehicle_reg_no = $4,
				emergency_contact_name = $5, emergency_contact_phone = $6, legal_name = $7, date_of_birth = $8, gender = $9,
				residential_state = $10, residential_district = $11, ss_portal_id_enc = $12, ss_portal_id_last4 = $13,
				pii_key_id = $14, version = version + 1 WHERE id = $1`,
				id, in.CityID, in.VehicleType, in.VehicleRegNo, in.EmergencyContact.Name, in.EmergencyContact.Phone,
				g.LegalName, g.DateOfBirth, g.Gender, g.ResidentialState, g.ResidentialDistrict, enc, last4, keyID)
		}
		if err != nil {
			return err
		}
		out, err = s.riderOf(ctx, tx, userID)
		return err
	})
	return out, created, err
}

// Submit sends the caller's application to ops.
func (s *service) Submit(ctx context.Context, userID uuid.UUID) (Rider, error) {
	var out Rider
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := s.riderOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		switch r.Status {
		case RiderUnderReview:
			out = r
			return nil
		case RiderApplied, RiderChangesRequested:
		default:
			return apperr.Conflict(apperr.CodeConflict, "Your application is "+humanStatus(r.Status)+".").With("riderStatus", r.Status)
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM riders WHERE id = $1 FOR UPDATE`, r.ID); err != nil {
			return err
		}
		docs, err := documentsOf(ctx, tx, r.ID, r.VehicleType)
		if err != nil {
			return err
		}
		if missing := unmet(docs.Requirements, DocPending, DocApproved); len(missing) > 0 {
			return apperr.Unprocessable(apperr.CodeKYCIncomplete, "Add the missing documents before you submit.").With("missing", missing)
		}
		if _, err := tx.Exec(ctx, `UPDATE riders SET status = 'UNDER_REVIEW', status_reason = NULL, kyc_status = 'PENDING',
			version = version + 1 WHERE id = $1`, r.ID); err != nil {
			return err
		}
		out, err = s.riderOf(ctx, tx, userID)
		return err
	})
	return out, err
}

// Me is the caller's rider record.
func (s *service) Me(ctx context.Context, userID uuid.UUID) (Rider, error) {
	return s.riderOf(ctx, s.deps.Pool, userID)
}

// SetAvailability takes the rider online or offline at their current location. A rider who is
// on a delivery stays on it; going offline waits until it is delivered or released.
func (s *service) SetAvailability(ctx context.Context, userID uuid.UUID, state string, loc LatLng) (Rider, error) {
	if state != StateAvailable && state != StateOffline {
		return Rider{}, fieldErr("state", "INVALID_ENUM", "must be AVAILABLE or OFFLINE")
	}
	if !loc.valid() {
		return Rider{}, apperr.Validation(apperr.FieldError{Field: "location", Code: apperr.CodeInvalidLocation, Detail: "share your location"})
	}
	now := s.deps.Clock.Now()
	var out Rider
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := s.activeRiderOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		var current string
		if err := tx.QueryRow(ctx, `SELECT state FROM rider_availability WHERE rider_id = $1 FOR UPDATE`, r.ID).Scan(&current); err != nil {
			return err
		}
		next := state
		if current == StateOnDelivery {
			if state == StateOffline {
				return apperr.Conflict(apperr.CodeRiderHasActiveDelivery, "Finish your delivery before you go offline.")
			}
			next = StateOnDelivery
		}
		_, err = tx.Exec(ctx, `UPDATE rider_availability SET
			state = $2,
			state_changed_at = CASE WHEN state = $2 THEN state_changed_at ELSE $3 END,
			online_since = CASE WHEN $2 = 'OFFLINE' THEN NULL WHEN state = 'OFFLINE' THEN $3 ELSE online_since END,
			offline_reason = CASE WHEN $2 = 'OFFLINE' THEN 'RIDER' ELSE NULL END,
			last_location = ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography,
			last_location_at = $3, last_seen_at = $3
			WHERE rider_id = $1`, r.ID, next, now, loc.Lng, loc.Lat)
		if err != nil {
			return err
		}
		out, err = s.riderOf(ctx, tx, userID)
		return err
	})
	return out, err
}

func humanStatus(status string) string {
	switch status {
	case RiderUnderReview:
		return "with our team for review"
	case RiderChangesRequested:
		return "waiting for your changes"
	default:
		return strings.ToLower(strings.ReplaceAll(status, "_", " "))
	}
}

// ---- Admin ----

// RiderFilter narrows the admin rider list.
type RiderFilter struct {
	Statuses []string
	States   []string
	Query    string
}

func opsOnly(p *auth.Principal) error {
	return adminWith(p, opsRoles, "Only ops can manage riders.")
}

// viewOnly lets finance read riders too.
func viewOnly(p *auth.Principal) error {
	return adminWith(p, viewRoles, "You cannot view riders.")
}

func adminWith(p *auth.Principal, roles []auth.Role, msg string) error {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(roles...) {
		return apperr.Forbidden(apperr.CodeForbidden, msg)
	}
	return nil
}

// AdminRiders lists riders in the admin's cities, newest first, up to 200.
func (s *service) AdminRiders(ctx context.Context, p *auth.Principal, f RiderFilter) ([]Rider, error) {
	if err := viewOnly(p); err != nil {
		return nil, err
	}
	q := `SELECT ` + riderColumns + riderFrom + ` WHERE ($1::uuid[] IS NULL OR r.city_id = ANY($1))
		AND ($2::text[] IS NULL OR r.status = ANY($2))
		AND ($3::text[] IS NULL OR a.state = ANY($3))
		AND ($4 = '' OR u.full_name ILIKE '%' || $4 || '%' OR u.phone_e164 LIKE '%' || $4 || '%' OR r.vehicle_reg_no ILIKE '%' || $4 || '%')
		ORDER BY r.created_at DESC LIMIT 200`
	var cities []uuid.UUID
	if len(p.CityScopes) > 0 {
		cities = p.CityScopes
	}
	rows, err := s.deps.Pool.Query(ctx, q, cities, nilIfEmpty(f.Statuses), nilIfEmpty(f.States), strings.TrimSpace(f.Query))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rider{}
	for rows.Next() {
		r, err := scanRider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func nilIfEmpty(v []string) []string {
	if len(v) == 0 {
		return nil
	}
	return v
}

func (s *service) adminLoad(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID) (Rider, error) {
	r, err := s.loadRider(ctx, q, `r.id = $1`, id)
	if err != nil {
		if apperr.IsCode(err, apperr.CodeNotFound) {
			return r, apperr.NotFound("Rider not found.")
		}
		return r, err
	}
	if !p.InCityScope(r.CityID) {
		return r, apperr.NotFound("Rider not found.")
	}
	return r, nil
}

// AdminRider is one rider for ops.
func (s *service) AdminRider(ctx context.Context, p *auth.Principal, id uuid.UUID) (Rider, error) {
	if err := viewOnly(p); err != nil {
		return Rider{}, err
	}
	r, err := s.adminLoad(ctx, s.deps.Pool, p, id)
	if err != nil {
		return r, err
	}
	docs, err := documentsOf(ctx, s.deps.Pool, r.ID, r.VehicleType)
	if err != nil {
		return r, err
	}
	// Finance sees only bank proof among the documents (12 §6.2).
	visible := docs.Items[:0]
	for _, d := range docs.Items {
		if docViewer(p, d.DocType) {
			visible = append(visible, d)
		}
	}
	docs.Items = visible
	r.Documents = &docs
	return r, nil
}

// riderAction locks a rider, checks its status, runs change and records the decision in the
// admin audit log in the same transaction.
func (s *service) riderAction(ctx context.Context, p *auth.Principal, id uuid.UUID, action string, stepUp bool,
	from []string, reason string, change func(tx pgx.Tx, r Rider) (map[string]any, error)) (Rider, error) {
	if err := opsOnly(p); err != nil {
		return Rider{}, err
	}
	if stepUp {
		ident, err := s.identity()
		if err != nil {
			return Rider{}, err
		}
		if err := ident.RequireStepUp(ctx, p); err != nil {
			return Rider{}, err
		}
	}
	var out Rider
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM riders WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		r, err := s.adminLoad(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if from != nil && !slices.Contains(from, r.Status) {
			return apperr.Conflict(apperr.CodeConflict, "This rider is "+humanStatus(r.Status)+".").With("currentStatus", r.Status)
		}
		changes, err := change(tx, r)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE riders SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		after, err := s.adminLoad(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if changes == nil {
			changes = map[string]any{}
		}
		if r.Status != after.Status {
			changes["status"] = map[string]string{"from": r.Status, "to": after.Status}
		}
		if err := s.record(ctx, tx, p, r.CityID, action, "rider", id, reason, changes); err != nil {
			return err
		}
		out = after
		return nil
	})
	return out, err
}

// record writes one admin audit entry inside tx.
func (s *service) record(ctx context.Context, tx pgx.Tx, p *auth.Principal, cityID uuid.UUID, action, resource string,
	id uuid.UUID, reason string, changes map[string]any) error {
	audit, ok := s.audit()
	if !ok {
		return nil
	}
	roles := make([]string, len(p.Roles))
	for i, r := range p.Roles {
		roles[i] = string(r)
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, adminaudit.Entry{
		OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
		SessionID: p.SessionID, RequestID: obs.RequestID(ctx), CityID: cityID, Action: action,
		ResourceType: resource, ResourceID: id, Outcome: adminaudit.OutcomeSuccess, Reason: reason,
		Changes: raw, RetentionClass: adminaudit.RetentionOps2Y,
	})
}

// Approve makes an applicant an active rider: grants the RIDER role in their city and opens
// their availability, offline. Needs a recent step-up.
func (s *service) Approve(ctx context.Context, p *auth.Principal, id uuid.UUID) (Rider, error) {
	now := s.deps.Clock.Now()
	return s.riderAction(ctx, p, id, "rider.approve", true, []string{RiderUnderReview}, "",
		func(tx pgx.Tx, r Rider) (map[string]any, error) {
			var missing []string
			if r.VehicleRegNo == nil && !slices.Contains(pedalVehicles, r.VehicleType) {
				missing = append(missing, "VEHICLE_REG_NO")
			}
			if r.LegalName == nil || r.DateOfBirth == nil {
				missing = append(missing, "GIG_REGISTRATION")
			}
			docs, err := documentsOf(ctx, tx, r.ID, r.VehicleType)
			if err != nil {
				return nil, err
			}
			missing = append(missing, unmet(docs.Requirements, DocApproved)...)
			if len(missing) > 0 {
				return nil, apperr.Unprocessable(apperr.CodeKYCIncomplete, "This application is not ready to approve.").With("missing", missing)
			}
			ident, err := s.identity()
			if err != nil {
				return nil, err
			}
			if _, err := ident.GrantRiderRole(ctx, tx, r.UserID, r.CityID, p.UserID); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `UPDATE riders SET status = 'ACTIVE', status_reason = NULL, kyc_status = 'VERIFIED', approved_at = $2,
				approved_by = $3, cash_limit_paise = coalesce(cash_limit_paise, $4) WHERE id = $1`,
				id, now, p.UserID, int64(DefaultCashLimit)); err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `INSERT INTO rider_availability (rider_id, city_id, state, offline_reason)
				VALUES ($1, $2, 'OFFLINE', 'RIDER') ON CONFLICT (rider_id) DO NOTHING`, id, r.CityID)
			return nil, err
		})
}

// Reject turns an application down.
func (s *service) Reject(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (Rider, error) {
	reason, err := trimLen("reason", reason, 3, 500)
	if err != nil {
		return Rider{}, err
	}
	return s.riderAction(ctx, p, id, "rider.reject", false, []string{RiderApplied, RiderUnderReview, RiderChangesRequested}, reason,
		func(tx pgx.Tx, _ Rider) (map[string]any, error) {
			_, err := tx.Exec(ctx, `UPDATE riders SET status = 'REJECTED', status_reason = $2 WHERE id = $1`, id, reason)
			return nil, err
		})
}

// Suspend stops a rider working: takes them offline and revokes the RIDER role. A rider in the
// middle of a delivery must finish or be unassigned first. Needs a recent step-up.
func (s *service) Suspend(ctx context.Context, p *auth.Principal, id uuid.UUID, code, note string) (Rider, error) {
	if !slices.Contains(suspendReasons, code) {
		return Rider{}, fieldErr("reasonCode", "INVALID_ENUM", "must be one of "+strings.Join(suspendReasons, ", "))
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 500 || (code == "OTHER" && len([]rune(note)) < 3) {
		return Rider{}, fieldErr("note", "OUT_OF_RANGE", "say why in 3 to 500 characters")
	}
	reason := code
	if note != "" {
		reason = code + ": " + note
	}
	return s.riderAction(ctx, p, id, "rider.suspend", true, []string{RiderActive}, reason,
		func(tx pgx.Tx, r Rider) (map[string]any, error) {
			var state string
			if err := tx.QueryRow(ctx, `SELECT state FROM rider_availability WHERE rider_id = $1 FOR UPDATE`, id).Scan(&state); err != nil && !db.IsNoRows(err) {
				return nil, err
			}
			if state == StateOnDelivery {
				return nil, apperr.Conflict(apperr.CodeRiderHasActiveDelivery, "This rider is on a delivery. Unassign it first.")
			}
			ident, err := s.identity()
			if err != nil {
				return nil, err
			}
			if err := ident.RevokeRiderRole(ctx, tx, r.UserID, p.UserID, "SUSPENDED: "+code); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `UPDATE rider_availability SET state = 'OFFLINE', offline_reason = 'SUSPENDED',
				online_since = NULL, state_changed_at = $2 WHERE rider_id = $1 AND state <> 'OFFLINE'`, id, s.deps.Clock.Now()); err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `UPDATE riders SET status = 'SUSPENDED', status_reason = $2 WHERE id = $1`, id, reason)
			return nil, err
		})
}

// Reinstate lets a suspended rider work again. They come back offline. Needs a recent step-up.
func (s *service) Reinstate(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (Rider, error) {
	reason, err := trimLen("reason", reason, 3, 500)
	if err != nil {
		return Rider{}, err
	}
	return s.riderAction(ctx, p, id, "rider.reinstate", true, []string{RiderSuspended}, reason,
		func(tx pgx.Tx, r Rider) (map[string]any, error) {
			ident, err := s.identity()
			if err != nil {
				return nil, err
			}
			if _, err := ident.GrantRiderRole(ctx, tx, r.UserID, r.CityID, p.UserID); err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `UPDATE riders SET status = 'ACTIVE', status_reason = NULL WHERE id = $1`, id)
			return nil, err
		})
}

// AdjustCash corrects a rider's cash in hand, most often to record COD cash they handed in.
func (s *service) AdjustCash(ctx context.Context, p *auth.Principal, id uuid.UUID, amount money.Money, direction, reason string) (Rider, error) {
	if amount.Currency != money.CurrencyINR || amount.AmountPaise <= 0 {
		return Rider{}, fieldErr("amount", "OUT_OF_RANGE", "must be a positive amount in INR")
	}
	if direction != "INCREASE" && direction != "DECREASE" {
		return Rider{}, fieldErr("direction", "INVALID_ENUM", "must be INCREASE or DECREASE")
	}
	reason, err := trimLen("reason", reason, 3, 500)
	if err != nil {
		return Rider{}, err
	}
	delta := amount.AmountPaise
	if direction == "DECREASE" {
		delta = -delta
	}
	return s.riderAction(ctx, p, id, "rider.cash_adjust", false, nil, reason,
		func(tx pgx.Tx, r Rider) (map[string]any, error) {
			var before, after int64
			err := tx.QueryRow(ctx, `SELECT cash_in_hand_paise FROM rider_availability WHERE rider_id = $1 FOR UPDATE`, id).Scan(&before)
			if db.IsNoRows(err) {
				return nil, apperr.Conflict(apperr.CodeConflict, "This rider has not been approved yet.")
			}
			if err != nil {
				return nil, err
			}
			after = before + delta
			if after < 0 {
				return nil, apperr.Unprocessable(apperr.CodeValidationFailed, "That is more than the cash this rider holds.").
					With("cashInHand", money.INR(money.Paise(before)))
			}
			if _, err := tx.Exec(ctx, `UPDATE rider_availability SET cash_in_hand_paise = $2::bigint, cod_blocked = $2::bigint >= $3::bigint
				WHERE rider_id = $1`, id, after, int64(r.CashLimit.Paise())); err != nil {
				return nil, err
			}
			return map[string]any{"cashInHandPaise": map[string]int64{"from": before, "to": after}, "direction": direction}, nil
		})
}
