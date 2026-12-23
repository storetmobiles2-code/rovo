package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
)

// Restaurant partner side (doc 05 §2–§4, doc 11 §2.4): onboarding applications, the outlet
// profile and hours, and taking orders on and off. Access is decided from restaurant_users on
// every request, never from the token's role snapshot, so a removed staff member loses access at
// once and an applicant (who has no role until approval) can still reach their application.

// PartnerAgreementVersion is the partner agreement an applicant signs on submit.
const PartnerAgreementVersion = "2026-01"

// Restaurant statuses (restaurants.status).
const (
	StatusDraft            = "DRAFT"
	StatusSubmitted        = "SUBMITTED"
	StatusChangesRequested = "CHANGES_REQUESTED"
	StatusRejected         = "REJECTED"
	StatusActive           = "ACTIVE"
	StatusSuspended        = "SUSPENDED"
	StatusOffboarded       = "OFFBOARDED"
)

// PermMenuEdit lets restaurant staff edit the menu (restaurant_users.permissions).
const PermMenuEdit = "MENU_EDIT"

// Go-live checklist (doc 05 §2.5): an outlet opens for orders only with a real menu and hours.
const (
	goLiveMinItems         = 5
	maxOpenApplications    = 3
	nearestCityFallbackM   = 50000
	applicationStatusOpen  = "('DRAFT','SUBMITTED','CHANGES_REQUESTED')"
	maxCuisinesPerOutlet   = 3
	maxSlotsPerDay         = 3
	partnerPauseMaxMinutes = 60
)

var (
	phoneRe   = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
	pinCodeRe = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	fssaiRe   = regexp.MustCompile(`^[0-9]{14}$`)
	hhmmRe    = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	slugTrim  = regexp.MustCompile(`[^a-z0-9]+`)
)

// partnerPauseReasons are the pause reasons a restaurant may give itself (reason_codes
// RESTAURANT_PAUSE with actor RESTAURANT).
var partnerPauseReasons = []string{"TOO_MANY_ORDERS", "STAFF_SHORTAGE", "KITCHEN_ISSUE", "OTHER"}

// PartnerRestaurant is schema PartnerRestaurant: the outlet as its owner and staff see it.
type PartnerRestaurant struct {
	ID               uuid.UUID         `json:"id"`
	Name             string            `json:"name"`
	NameI18n         map[string]string `json:"nameI18n"`
	Slug             string            `json:"slug"`
	Status           string            `json:"status"`
	StatusReason     *string           `json:"statusReason"`
	ReviewNote       *string           `json:"reviewNote"`
	MyRole           string            `json:"myRole"`
	MyPermissions    []string          `json:"myPermissions"`
	DietType         string            `json:"dietType"`
	CuisineCodes     []string          `json:"cuisineCodes"`
	Description      *string           `json:"description"`
	LegalName        *string           `json:"legalName"`
	Phone            string            `json:"phone"`
	AddressLine      string            `json:"addressLine"`
	Landmark         *string           `json:"landmark"`
	PinCode          string            `json:"pinCode"`
	Location         pgeo.Point        `json:"location"`
	CityID           uuid.UUID         `json:"cityId"`
	ZoneID           *uuid.UUID        `json:"zoneId"`
	FSSAILicenseNo   *string           `json:"fssaiLicenseNo"`
	FSSAIValidUntil  *string           `json:"fssaiValidUntil"`
	MinOrderPaise    int64             `json:"minOrderPaise"`
	AvgPrepTimeMin   int               `json:"avgPrepTimeMin"`
	PackagingMode    string            `json:"packagingMode"`
	AcceptingOrders  bool              `json:"acceptingOrders"`
	PausedUntil      *time.Time        `json:"pausedUntil"`
	PauseReason      *string           `json:"pauseReason"`
	MenuVersion      int               `json:"menuVersion"`
	Hours            []DaySlots        `json:"hours"`
	AgreementVersion *string           `json:"agreementVersion"`
	SubmittedAt      *time.Time        `json:"submittedAt"`
	Logo             *files.Image      `json:"logo"`
	Cover            *files.Image      `json:"cover"`
	Version          int               `json:"version"`

	logoID, coverID *uuid.UUID
}

// ApplicationLocation is schema LatLng.
type ApplicationLocation struct {
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	AccuracyM *int    `json:"accuracyM,omitempty"`
}

// ApplicationInput creates an application. Every field is required except the pointers.
type ApplicationInput struct {
	Name            string              `json:"name"`
	NameI18n        map[string]string   `json:"nameI18n"`
	Phone           string              `json:"phone"`
	Address         string              `json:"address"`
	Landmark        *string             `json:"landmark"`
	Location        ApplicationLocation `json:"location"`
	PinCode         string              `json:"pinCode"`
	LocalityID      *uuid.UUID          `json:"localityId"`
	CuisineCodes    []string            `json:"cuisineCodes"`
	DietType        string              `json:"dietType"`
	LegalName       *string             `json:"legalName"`
	FSSAILicenseNo  *string             `json:"fssaiLicenseNo"`
	FSSAIValidUntil *string             `json:"fssaiValidUntil"`
}

// ApplicationPatch edits a draft application; nil fields stay as they are. Explicit JSON null is
// not distinguished from a missing field, so optional fields are cleared with an empty string;
// the logo and cover ids are the exception and take null to remove the image.
type ApplicationPatch struct {
	Name            *string              `json:"name"`
	NameI18n        map[string]string    `json:"nameI18n"`
	LogoFileID      optionalID           `json:"logoFileId"`
	CoverFileID     optionalID           `json:"coverFileId"`
	Phone           *string              `json:"phone"`
	Address         *string              `json:"address"`
	Landmark        *string              `json:"landmark"`
	Location        *ApplicationLocation `json:"location"`
	PinCode         *string              `json:"pinCode"`
	CuisineCodes    []string             `json:"cuisineCodes"`
	DietType        *string              `json:"dietType"`
	LegalName       *string              `json:"legalName"`
	FSSAILicenseNo  *string              `json:"fssaiLicenseNo"`
	FSSAIValidUntil *string              `json:"fssaiValidUntil"`
}

// ApplicationCreated is the createRestaurantApplication response.
type ApplicationCreated struct {
	RestaurantID       uuid.UUID         `json:"restaurantId"`
	Status             string            `json:"status"`
	OutsideServiceArea bool              `json:"outsideServiceArea"`
	Restaurant         PartnerRestaurant `json:"restaurant"`
}

// SubmitInput signs the partner agreement and sends the application for review.
type SubmitInput struct {
	AgreementVersion string    `json:"agreementVersion"`
	OTPChallengeID   uuid.UUID `json:"otpChallengeId"`
	OTPCode          string    `json:"otpCode"`
}

// ProfilePatch is updateMyRestaurant's body; nil fields stay as they are. logoFileId and
// coverFileId take a READY upload of the matching purpose, or null to remove the image.
type ProfilePatch struct {
	NameI18n       map[string]string `json:"nameI18n"`
	Description    *string           `json:"description"`
	MinOrderPaise  *int64            `json:"minOrderPaise"`
	AvgPrepTimeMin *int              `json:"avgPrepTimeMin"`
	PackagingMode  *string           `json:"packagingMode"`
	LogoFileID     optionalID        `json:"logoFileId"`
	CoverFileID    optionalID        `json:"coverFileId"`
}

// outletMedia is the translated name and images an owner may set on an application or outlet.
type outletMedia struct {
	nameI18n    map[string]string
	logo, cover optionalID
}

// setOutletMedia checks and stores the translated name, logo and cover inside the caller's
// transaction. The caller bumps the restaurant version.
func (s *service) setOutletMedia(ctx context.Context, tx pgx.Tx, userID, restaurantID uuid.UUID, m outletMedia) error {
	var i18n []byte
	if m.nameI18n != nil {
		var err error
		if i18n, err = cleanI18n("nameI18n", m.nameI18n, 80); err != nil {
			return err
		}
	}
	fs := files.New(s.deps)
	for _, f := range []struct {
		v       optionalID
		purpose files.Purpose
		field   string
	}{{m.logo, files.PurposeRestaurantLogo, "logoFileId"}, {m.cover, files.PurposeRestaurantCover, "coverFileId"}} {
		if f.v.ID != nil {
			if err := checkImage(ctx, tx, fs, userID, *f.v.ID, f.purpose, f.field); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE restaurants SET name_i18n = coalesce($2, name_i18n),
		logo_file_id = CASE WHEN $3 THEN $4 ELSE logo_file_id END,
		cover_file_id = CASE WHEN $5 THEN $6 ELSE cover_file_id END WHERE id = $1`,
		restaurantID, i18n, m.logo.Set, m.logo.ID, m.cover.Set, m.cover.ID)
	return err
}

// membership is a member's standing at one restaurant.
type membership struct {
	restaurantID uuid.UUID
	cityID       uuid.UUID
	role         auth.Role
	permissions  []string
	status       string // the restaurant's status
	approved     bool   // the member holds a live user_roles grant for this restaurant
	version      int
}

func (m membership) owner() bool { return m.role == auth.RoleRestaurantOwner }

func (m membership) canEditMenu() bool {
	return m.owner() || slices.Contains(m.permissions, PermMenuEdit)
}

func (s *service) identity() (identity.Service, error) {
	id, ok := s.deps.Service(app.ServiceIdentity).(identity.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Sign-in service unavailable.")
	}
	return id, nil
}

var errNotMember = apperr.NotFound("Restaurant not found.")

// member loads the caller's membership; outsiders get 404 so restaurant ids do not leak. With
// lock, the restaurant row is locked for the rest of tx.
func (s *service) member(ctx context.Context, q db.Querier, userID, restaurantID uuid.UUID, lock bool) (membership, error) {
	sql := `SELECT r.id, r.city_id, ru.role, ru.permissions, r.status, r.version,
	       EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = ru.user_id AND ur.restaurant_id = r.id
	                AND ur.role = ru.role AND ur.revoked_at IS NULL)
	  FROM restaurant_users ru JOIN restaurants r ON r.id = ru.restaurant_id
	 WHERE ru.restaurant_id = $1 AND ru.user_id = $2 AND ru.status = 'ACTIVE'`
	if lock {
		sql += ` FOR UPDATE OF r`
	}
	var (
		m    membership
		role string
	)
	err := q.QueryRow(ctx, sql, restaurantID, userID).Scan(&m.restaurantID, &m.cityID, &role, &m.permissions, &m.status, &m.version, &m.approved)
	if db.IsNoRows(err) {
		return membership{}, errNotMember
	}
	if err != nil {
		return membership{}, err
	}
	m.role = auth.Role(role)
	return m, nil
}

// operator loads the membership of an approved member of a live (or suspended) outlet: the
// gate for everything past onboarding.
func (s *service) operator(ctx context.Context, q db.Querier, userID, restaurantID uuid.UUID, lock bool) (membership, error) {
	m, err := s.member(ctx, q, userID, restaurantID, lock)
	if err != nil {
		return m, err
	}
	if !m.approved || (m.status != StatusActive && m.status != StatusSuspended) {
		return membership{}, errNotMember
	}
	return m, nil
}

func requireOwner(m membership) error {
	if !m.owner() {
		return apperr.Forbidden(apperr.CodeForbidden, "Only the outlet owner can do this.")
	}
	return nil
}

func checkVersion(m membership, ifMatch int) error {
	if ifMatch != m.version {
		return apperr.PreconditionFailed(m.version)
	}
	return nil
}

// --- Onboarding -----------------------------------------------------------------------------

func trimPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func slugify(name string, id uuid.UUID) string {
	base := strings.Trim(slugTrim.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 60 {
		base = strings.TrimRight(base[:60], "-")
	}
	// The id is a UUIDv7, whose leading hex digits are a timestamp; take the random tail.
	hex := strings.ReplaceAll(id.String(), "-", "")
	suffix := hex[len(hex)-6:]
	if base == "" {
		return "outlet-" + suffix
	}
	return base + "-" + suffix
}

// validFSSAIDate parses an FSSAI expiry and requires it to be in the future.
func validFSSAIDate(raw string, now time.Time) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, fieldErr("fssaiValidUntil", "INVALID_DATE", "use YYYY-MM-DD")
	}
	if !d.After(now) {
		return time.Time{}, fieldErr("fssaiValidUntil", "EXPIRED", "the licence has expired")
	}
	return d, nil
}

// cuisineIDs resolves 1–3 active cuisine codes, keeping their order (the first is primary).
func cuisineIDs(ctx context.Context, q db.Querier, codes []string) ([]uuid.UUID, error) {
	if len(codes) == 0 || len(codes) > maxCuisinesPerOutlet {
		return nil, fieldErr("cuisineCodes", "OUT_OF_RANGE", "choose 1 to 3 cuisines")
	}
	ids := make([]uuid.UUID, 0, len(codes))
	seen := map[string]bool{}
	for _, c := range codes {
		c = strings.ToUpper(strings.TrimSpace(c))
		if seen[c] {
			continue
		}
		seen[c] = true
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT id FROM cuisines WHERE code = $1 AND is_active`, c).Scan(&id)
		if db.IsNoRows(err) {
			return nil, fieldErr("cuisineCodes", "UNKNOWN_CUISINE", c+" is not a cuisine we list")
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func setCuisines(ctx context.Context, tx pgx.Tx, restaurantID uuid.UUID, ids []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM restaurant_cuisines WHERE restaurant_id = $1`, restaurantID); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO restaurant_cuisines (restaurant_id, cuisine_id, is_primary) VALUES ($1, $2, $3)`,
			restaurantID, id, i == 0); err != nil {
			return err
		}
	}
	return nil
}

// placeOutlet finds the city (and zone, when the pin is inside one) for an outlet's location. A
// pin outside every zone still gets the nearest city within 50 km, so restaurants can sign up
// before ops draw the zone; outsideServiceArea tells the applicant.
func (s *service) placeOutlet(ctx context.Context, loc ApplicationLocation) (cityID uuid.UUID, zoneID *uuid.UUID, outside bool, err error) {
	pin := pgeo.Point{Lat: loc.Lat, Lng: loc.Lng}
	if !pin.Valid() {
		return uuid.Nil, nil, false, fieldErr("location", "INVALID_LOCATION", "pick the outlet on the map")
	}
	g, err := s.geo()
	if err != nil {
		return uuid.Nil, nil, false, err
	}
	cov, err := g.Resolve(ctx, pin)
	if err != nil {
		return uuid.Nil, nil, false, err
	}
	if cov.Status != geo.StatusOutsideService {
		z := cov.ZoneID
		return cov.CityID, &z, false, nil
	}
	err = s.deps.Pool.QueryRow(ctx, `SELECT id FROM cities
		WHERE status IN ('PLANNED','LIVE','PAUSED')
		  AND ST_DWithin(centroid, ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography, $3)
		ORDER BY centroid <-> ST_SetSRID(ST_MakePoint($1, $2), 4326)::geography LIMIT 1`,
		pin.Lng, pin.Lat, nearestCityFallbackM).Scan(&cityID)
	if db.IsNoRows(err) {
		return uuid.Nil, nil, false, apperr.Unprocessable(apperr.CodeOutsideServiceArea, "We are not in this area yet.")
	}
	return cityID, nil, true, err
}

func validateApplication(in *ApplicationInput, now time.Time) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	in.Landmark, in.LegalName = trimPtr(in.Landmark), trimPtr(in.LegalName)
	in.FSSAILicenseNo, in.FSSAIValidUntil = trimPtr(in.FSSAILicenseNo), trimPtr(in.FSSAIValidUntil)
	switch n := len([]rune(in.Name)); {
	case n < 2 || n > 80:
		return fieldErr("name", "OUT_OF_RANGE", "use 2 to 80 characters")
	case restrictedTerm(in.Name) != "":
		return fieldErr("name", "RESTRICTED_TERM", "outlets selling alcohol or tobacco cannot join")
	}
	if !phoneRe.MatchString(in.Phone) {
		return fieldErr("phone", "INVALID_PHONE", "use an Indian mobile number in +91 format")
	}
	if n := len([]rune(in.Address)); n < 5 || n > 200 {
		return fieldErr("address", "OUT_OF_RANGE", "use 5 to 200 characters")
	}
	if in.Landmark != nil && len([]rune(*in.Landmark)) > 100 {
		return fieldErr("landmark", "TOO_LONG", "use at most 100 characters")
	}
	if in.LegalName != nil && len([]rune(*in.LegalName)) > 120 {
		return fieldErr("legalName", "TOO_LONG", "use at most 120 characters")
	}
	if !pinCodeRe.MatchString(in.PinCode) {
		return fieldErr("pinCode", "INVALID_PIN_CODE", "use a 6-digit PIN code")
	}
	if in.DietType != "PURE_VEG" && in.DietType != "MIXED" {
		return fieldErr("dietType", "INVALID_ENUM", "must be PURE_VEG or MIXED")
	}
	if in.FSSAILicenseNo != nil && !fssaiRe.MatchString(*in.FSSAILicenseNo) {
		return fieldErr("fssaiLicenseNo", "INVALID_FSSAI", "an FSSAI licence number has 14 digits")
	}
	if in.FSSAIValidUntil != nil {
		if _, err := validFSSAIDate(*in.FSSAIValidUntil, now); err != nil {
			return err
		}
	}
	return nil
}

// CreateApplication starts a DRAFT restaurant with the caller as its owner (no role yet).
func (s *service) CreateApplication(ctx context.Context, userID uuid.UUID, in ApplicationInput) (ApplicationCreated, error) {
	now := s.deps.Clock.Now()
	if err := validateApplication(&in, now); err != nil {
		return ApplicationCreated{}, err
	}
	nameI18n, err := cleanI18n("nameI18n", in.NameI18n, 80)
	if err != nil {
		return ApplicationCreated{}, err
	}
	cityID, zoneID, outside, err := s.placeOutlet(ctx, in.Location)
	if err != nil {
		return ApplicationCreated{}, err
	}
	id := s.deps.IDs.NewID()
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		// Serialise one member's applications so the open-application cap holds.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
			return err
		}
		var rider bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles WHERE user_id = $1 AND role = 'RIDER' AND revoked_at IS NULL)`,
			userID).Scan(&rider); err != nil {
			return err
		}
		if rider {
			return apperr.Conflict(apperr.CodeConflict, "A rider account cannot also run a restaurant.")
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM restaurants r JOIN restaurant_users ru ON ru.restaurant_id = r.id
			WHERE ru.user_id = $1 AND ru.status = 'ACTIVE' AND r.status IN `+applicationStatusOpen, userID).Scan(&open); err != nil {
			return err
		}
		if open >= maxOpenApplications {
			return apperr.Conflict(apperr.CodeConflict, "You already have 3 applications in progress.")
		}
		cuisines, err := cuisineIDs(ctx, tx, in.CuisineCodes)
		if err != nil {
			return err
		}
		var localityID *uuid.UUID
		if in.LocalityID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM localities WHERE id = $1 AND city_id = $2 AND is_active)`,
				*in.LocalityID, cityID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return fieldErr("localityId", "UNKNOWN_LOCALITY", "pick a locality in this city")
			}
			localityID = in.LocalityID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO restaurants (id, city_id, zone_id, locality_id, slug, name, legal_name, status,
			  diet_type, phone_e164, address_line, landmark, pin_code, location, fssai_license_no, fssai_valid_until, created_by,
			  name_i18n)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'DRAFT', $8, $9, $10, $11, $12,
			  ST_SetSRID(ST_MakePoint($13, $14), 4326)::geography, $15, $16::date, $17, $18)`,
			id, cityID, zoneID, localityID, slugify(in.Name, id), in.Name, in.LegalName, in.DietType, in.Phone, in.Address,
			in.Landmark, in.PinCode, in.Location.Lng, in.Location.Lat, in.FSSAILicenseNo, in.FSSAIValidUntil, userID,
			nameI18n); err != nil {
			return err
		}
		if err := setCuisines(ctx, tx, id, cuisines); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO restaurant_users (id, restaurant_id, user_id, role, permissions)
			VALUES ($1, $2, $3, 'RESTAURANT_OWNER', '{}')`, s.deps.IDs.NewID(), id, userID)
		return err
	})
	if err != nil {
		return ApplicationCreated{}, err
	}
	r, err := s.PartnerRestaurant(ctx, userID, id)
	if err != nil {
		return ApplicationCreated{}, err
	}
	return ApplicationCreated{RestaurantID: id, Status: StatusDraft, OutsideServiceArea: outside, Restaurant: r}, nil
}

// editableApplication loads the owner's application in a state the applicant may change.
func (s *service) editableApplication(ctx context.Context, q db.Querier, userID, restaurantID uuid.UUID, lock bool) (membership, error) {
	m, err := s.member(ctx, q, userID, restaurantID, lock)
	if err != nil {
		return m, err
	}
	if err := requireOwner(m); err != nil {
		return m, err
	}
	if m.status != StatusDraft && m.status != StatusChangesRequested {
		return m, apperr.Conflict(apperr.CodeConflict, "This application is "+strings.ToLower(m.status)+" and cannot be changed.").
			With("currentStatus", m.status)
	}
	return m, nil
}

// UpdateApplication edits a DRAFT or CHANGES_REQUESTED application (owner, If-Match).
func (s *service) UpdateApplication(ctx context.Context, userID, restaurantID uuid.UUID, ifMatch int, p ApplicationPatch) (PartnerRestaurant, error) {
	now := s.deps.Clock.Now()
	var place *struct {
		city    uuid.UUID
		zone    *uuid.UUID
		changed bool
	}
	if p.Location != nil {
		city, zone, _, err := s.placeOutlet(ctx, *p.Location)
		if err != nil {
			return PartnerRestaurant{}, err
		}
		place = &struct {
			city    uuid.UUID
			zone    *uuid.UUID
			changed bool
		}{city, zone, true}
	}
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		m, err := s.editableApplication(ctx, tx, userID, restaurantID, true)
		if err != nil {
			return err
		}
		if err := checkVersion(m, ifMatch); err != nil {
			return err
		}
		// Start from the stored application, apply the patch, and validate the whole.
		var cur ApplicationInput
		var validUntil *time.Time
		if err := tx.QueryRow(ctx, `SELECT name, phone_e164, address_line, landmark, pin_code, diet_type, legal_name,
			       fssai_license_no, fssai_valid_until, ST_Y(location::geometry), ST_X(location::geometry)
			  FROM restaurants WHERE id = $1`, restaurantID).
			Scan(&cur.Name, &cur.Phone, &cur.Address, &cur.Landmark, &cur.PinCode, &cur.DietType, &cur.LegalName,
				&cur.FSSAILicenseNo, &validUntil, &cur.Location.Lat, &cur.Location.Lng); err != nil {
			return err
		}
		if validUntil != nil {
			v := validUntil.Format(time.DateOnly)
			cur.FSSAIValidUntil = &v
		}
		for dst, src := range map[*string]*string{&cur.Name: p.Name, &cur.Phone: p.Phone, &cur.Address: p.Address,
			&cur.PinCode: p.PinCode, &cur.DietType: p.DietType} {
			if src != nil {
				*dst = *src
			}
		}
		for dst, src := range map[**string]*string{&cur.Landmark: p.Landmark, &cur.LegalName: p.LegalName,
			&cur.FSSAILicenseNo: p.FSSAILicenseNo, &cur.FSSAIValidUntil: p.FSSAIValidUntil} {
			if src != nil {
				*dst = src
			}
		}
		if p.Location != nil {
			cur.Location = *p.Location
		}
		if err := validateApplication(&cur, now); err != nil {
			return err
		}
		if p.CuisineCodes != nil {
			ids, err := cuisineIDs(ctx, tx, p.CuisineCodes)
			if err != nil {
				return err
			}
			if err := setCuisines(ctx, tx, restaurantID, ids); err != nil {
				return err
			}
		}
		if place != nil {
			if _, err := tx.Exec(ctx, `UPDATE restaurants SET city_id = $2, zone_id = $3, locality_id = NULL,
				location = ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography WHERE id = $1`,
				restaurantID, place.city, place.zone, cur.Location.Lng, cur.Location.Lat); err != nil {
				return err
			}
		}
		if err := s.setOutletMedia(ctx, tx, userID, restaurantID, outletMedia{p.NameI18n, p.LogoFileID, p.CoverFileID}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE restaurants SET name = $2, phone_e164 = $3, address_line = $4, landmark = $5,
			pin_code = $6, diet_type = $7, legal_name = $8, fssai_license_no = $9, fssai_valid_until = $10::date,
			version = version + 1 WHERE id = $1`,
			restaurantID, cur.Name, cur.Phone, cur.Address, cur.Landmark, cur.PinCode, cur.DietType, cur.LegalName,
			cur.FSSAILicenseNo, cur.FSSAIValidUntil)
		return err
	})
	if err != nil {
		return PartnerRestaurant{}, err
	}
	return s.PartnerRestaurant(ctx, userID, restaurantID)
}

// StartAgreementOTP sends the code the applicant enters to sign the partner agreement.
func (s *service) StartAgreementOTP(ctx context.Context, userID, restaurantID uuid.UUID, ip string) (identity.Challenge, error) {
	if _, err := s.editableApplication(ctx, s.deps.Pool, userID, restaurantID, false); err != nil {
		return identity.Challenge{}, err
	}
	id, err := s.identity()
	if err != nil {
		return identity.Challenge{}, err
	}
	return id.StartAgreementOTP(ctx, userID, auth.AudienceRestaurant, ip)
}

// missingKYC lists what an application still needs before it can be submitted.
func missingKYC(ctx context.Context, q db.Querier, restaurantID uuid.UUID, now time.Time) ([]string, error) {
	var (
		fssai      *string
		validUntil *time.Time
		cuisines   int
	)
	if err := q.QueryRow(ctx, `SELECT fssai_license_no, fssai_valid_until,
		       (SELECT count(*) FROM restaurant_cuisines WHERE restaurant_id = r.id)
		  FROM restaurants r WHERE id = $1`, restaurantID).Scan(&fssai, &validUntil, &cuisines); err != nil {
		return nil, err
	}
	var missing []string
	if fssai == nil {
		missing = append(missing, "FSSAI_LICENSE_NO")
	}
	if validUntil == nil || !validUntil.After(now) {
		missing = append(missing, "FSSAI_VALID_UNTIL")
	}
	if cuisines == 0 {
		missing = append(missing, "CUISINES")
	}
	docs, err := missingDocs(ctx, q, restaurantID, KYCPending, KYCApproved)
	if err != nil {
		return nil, err
	}
	return append(missing, docs...), nil
}

// SubmitApplication signs the agreement with a fresh code and sends the application to ops.
func (s *service) SubmitApplication(ctx context.Context, userID, restaurantID uuid.UUID, in SubmitInput) (string, error) {
	now := s.deps.Clock.Now()
	if in.AgreementVersion != PartnerAgreementVersion {
		return "", fieldErr("agreementVersion", "STALE_AGREEMENT", "sign the current partner agreement ("+PartnerAgreementVersion+")")
	}
	if in.OTPChallengeID == uuid.Nil {
		return "", fieldErr("otpChallengeId", "REQUIRED", "request a code first")
	}
	// Check everything that does not need the code first, so a refusal does not use it up.
	if _, err := s.editableApplication(ctx, s.deps.Pool, userID, restaurantID, false); err != nil {
		return "", err
	}
	missing, err := missingKYC(ctx, s.deps.Pool, restaurantID, now)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		return "", apperr.Unprocessable(apperr.CodeKYCIncomplete, "Add the missing details before you submit.").With("missing", missing)
	}
	id, err := s.identity()
	if err != nil {
		return "", err
	}
	if err := id.ConfirmAgreementOTP(ctx, userID, in.OTPChallengeID, in.OTPCode); err != nil {
		return "", err
	}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := s.editableApplication(ctx, tx, userID, restaurantID, true); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE restaurants SET status = 'SUBMITTED', submitted_at = $2, agreement_version = $3,
			agreement_accepted_at = $2, agreement_accepted_by = $4, review_note = NULL, status_reason = NULL,
			version = version + 1 WHERE id = $1`, restaurantID, now, in.AgreementVersion, userID)
		return err
	})
	if err != nil {
		return "", err
	}
	return StatusSubmitted, nil
}

// --- Outlet profile and state ---------------------------------------------------------------

const partnerColumns = `r.id, r.name, r.name_i18n, r.slug, r.status, r.status_reason, r.review_note, r.diet_type,
	r.description, r.legal_name, coalesce(r.phone_e164, ''), r.address_line, r.landmark, r.pin_code,
	ST_Y(r.location::geometry), ST_X(r.location::geometry), r.city_id, r.zone_id, r.fssai_license_no, r.fssai_valid_until,
	r.min_order_paise, r.avg_prep_time_min, r.packaging_mode, r.accepting_orders, r.paused_until, r.pause_reason,
	r.menu_version, r.agreement_version, r.submitted_at, r.version, ru.role, ru.permissions,
	coalesce((SELECT array_agg(c.code ORDER BY rc.is_primary DESC, c.sort_order, c.code)
	            FROM restaurant_cuisines rc JOIN cuisines c ON c.id = rc.cuisine_id WHERE rc.restaurant_id = r.id), '{}'),
	r.logo_file_id, r.cover_file_id`

func scanPartner(row scanner) (PartnerRestaurant, error) {
	var (
		p          PartnerRestaurant
		i18n       []byte
		validUntil *time.Time
	)
	err := row.Scan(&p.ID, &p.Name, &i18n, &p.Slug, &p.Status, &p.StatusReason, &p.ReviewNote, &p.DietType,
		&p.Description, &p.LegalName, &p.Phone, &p.AddressLine, &p.Landmark, &p.PinCode,
		&p.Location.Lat, &p.Location.Lng, &p.CityID, &p.ZoneID, &p.FSSAILicenseNo, &validUntil,
		&p.MinOrderPaise, &p.AvgPrepTimeMin, &p.PackagingMode, &p.AcceptingOrders, &p.PausedUntil, &p.PauseReason,
		&p.MenuVersion, &p.AgreementVersion, &p.SubmittedAt, &p.Version, &p.MyRole, &p.MyPermissions, &p.CuisineCodes,
		&p.logoID, &p.coverID)
	if err != nil {
		return p, err
	}
	p.NameI18n = i18nMap(i18n)
	if validUntil != nil {
		v := validUntil.Format(time.DateOnly)
		p.FSSAIValidUntil = &v
	}
	if p.MyPermissions == nil {
		p.MyPermissions = []string{}
	}
	return p, nil
}

func (s *service) hoursOf(ctx context.Context, q db.Querier, restaurantIDs []uuid.UUID) (map[uuid.UUID][]slot, error) {
	rows, err := q.Query(ctx, `SELECT restaurant_id, day_of_week, opens_at, closes_at FROM restaurant_operating_hours
		WHERE restaurant_id = ANY($1) ORDER BY day_of_week, opens_at`, restaurantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]slot{}
	for rows.Next() {
		var (
			id          uuid.UUID
			day         int
			open, close time.Time
		)
		if err := rows.Scan(&id, &day, &open, &close); err != nil {
			return nil, err
		}
		out[id] = append(out[id], slot{day: day, opens: open.Hour()*60 + open.Minute(), closes: close.Hour()*60 + close.Minute()})
	}
	return out, rows.Err()
}

// MyRestaurants lists the outlets and applications the caller belongs to.
func (s *service) MyRestaurants(ctx context.Context, userID uuid.UUID) ([]PartnerRestaurant, error) {
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+partnerColumns+`
		FROM restaurant_users ru JOIN restaurants r ON r.id = ru.restaurant_id
		WHERE ru.user_id = $1 AND ru.status = 'ACTIVE' AND r.status <> 'OFFBOARDED'
		ORDER BY r.created_at`, userID)
	if err != nil {
		return nil, err
	}
	out := []PartnerRestaurant{}
	var ids []uuid.UUID
	for rows.Next() {
		p, err := scanPartner(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
		ids = append(ids, p.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hours, err := s.hoursOf(ctx, s.deps.Pool, ids)
	if err != nil {
		return nil, err
	}
	var fileIDs []uuid.UUID
	for i := range out {
		out[i].Hours = hoursView(hours[out[i].ID])
		fileIDs = appendID(appendID(fileIDs, out[i].logoID), out[i].coverID)
	}
	images, err := s.publicImages(ctx, fileIDs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Logo, out[i].Cover = files.Ref(images, out[i].logoID), files.Ref(images, out[i].coverID)
	}
	return out, nil
}

// PartnerRestaurant returns one outlet or application as its member sees it.
func (s *service) PartnerRestaurant(ctx context.Context, userID, restaurantID uuid.UUID) (PartnerRestaurant, error) {
	p, err := scanPartner(s.deps.Pool.QueryRow(ctx, `SELECT `+partnerColumns+`
		FROM restaurant_users ru JOIN restaurants r ON r.id = ru.restaurant_id
		WHERE ru.restaurant_id = $1 AND ru.user_id = $2 AND ru.status = 'ACTIVE'`, restaurantID, userID))
	if db.IsNoRows(err) {
		return PartnerRestaurant{}, errNotMember
	}
	if err != nil {
		return PartnerRestaurant{}, err
	}
	hours, err := s.hoursOf(ctx, s.deps.Pool, []uuid.UUID{restaurantID})
	if err != nil {
		return PartnerRestaurant{}, err
	}
	p.Hours = hoursView(hours[restaurantID])
	images, err := s.publicImages(ctx, appendID(appendID(nil, p.logoID), p.coverID))
	if err != nil {
		return PartnerRestaurant{}, err
	}
	p.Logo, p.Cover = files.Ref(images, p.logoID), files.Ref(images, p.coverID)
	return p, nil
}

// UpdateProfile changes the operating details of a live outlet (owner, If-Match).
func (s *service) UpdateProfile(ctx context.Context, userID, restaurantID uuid.UUID, ifMatch int, p ProfilePatch) (PartnerRestaurant, error) {
	if p.Description != nil {
		d := strings.TrimSpace(*p.Description)
		p.Description = &d
		if len([]rune(d)) > 500 {
			return PartnerRestaurant{}, fieldErr("description", "TOO_LONG", "use at most 500 characters")
		}
		if t := restrictedTerm(d); t != "" {
			return PartnerRestaurant{}, fieldErr("description", "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
		}
	}
	if p.MinOrderPaise != nil && (*p.MinOrderPaise < 0 || *p.MinOrderPaise > 100000) {
		return PartnerRestaurant{}, fieldErr("minOrderPaise", "OUT_OF_RANGE", "must be between ₹0 and ₹1,000")
	}
	if p.AvgPrepTimeMin != nil && (*p.AvgPrepTimeMin < 5 || *p.AvgPrepTimeMin > 90) {
		return PartnerRestaurant{}, fieldErr("avgPrepTimeMin", "OUT_OF_RANGE", "must be between 5 and 90 minutes")
	}
	if p.PackagingMode != nil && !slices.Contains([]string{"PER_ITEM", "PER_ORDER", "NONE"}, *p.PackagingMode) {
		return PartnerRestaurant{}, fieldErr("packagingMode", "INVALID_ENUM", "must be PER_ITEM, PER_ORDER or NONE")
	}
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		m, err := s.operator(ctx, tx, userID, restaurantID, true)
		if err != nil {
			return err
		}
		if err := requireOwner(m); err != nil {
			return err
		}
		if err := checkVersion(m, ifMatch); err != nil {
			return err
		}
		if err := s.setOutletMedia(ctx, tx, userID, restaurantID, outletMedia{p.NameI18n, p.LogoFileID, p.CoverFileID}); err != nil {
			return err
		}
		var desc *string
		clearDesc := false
		if p.Description != nil {
			if *p.Description == "" {
				clearDesc = true
			} else {
				desc = p.Description
			}
		}
		_, err = tx.Exec(ctx, `UPDATE restaurants SET
			description = CASE WHEN $2 THEN NULL ELSE coalesce($3, description) END,
			min_order_paise = coalesce($4, min_order_paise), avg_prep_time_min = coalesce($5, avg_prep_time_min),
			packaging_mode = coalesce($6, packaging_mode), version = version + 1 WHERE id = $1`,
			restaurantID, clearDesc, desc, p.MinOrderPaise, p.AvgPrepTimeMin, p.PackagingMode)
		return err
	})
	if err != nil {
		return PartnerRestaurant{}, err
	}
	return s.PartnerRestaurant(ctx, userID, restaurantID)
}

// parseWeek validates a weekly schedule: up to 3 non-overlapping windows a day. A window whose
// close is at or before its open runs past midnight.
func parseWeek(week []DaySlots) ([]slot, error) {
	var out []slot
	seenDay := map[int]bool{}
	for i, d := range week {
		f := fmt.Sprintf("week[%d]", i)
		if d.DayOfWeek < 1 || d.DayOfWeek > 7 {
			return nil, fieldErr(f+".dayOfWeek", "OUT_OF_RANGE", "must be 1 (Monday) to 7 (Sunday)")
		}
		if seenDay[d.DayOfWeek] {
			return nil, fieldErr(f+".dayOfWeek", "DUPLICATE_DAY", "each day appears once")
		}
		seenDay[d.DayOfWeek] = true
		if len(d.Slots) > maxSlotsPerDay {
			return nil, fieldErr(f+".slots", "TOO_MANY", "at most 3 windows a day")
		}
		var day []slot
		for j, sl := range d.Slots {
			sf := fmt.Sprintf("%s.slots[%d]", f, j)
			if !hhmmRe.MatchString(sl.OpensAt) || !hhmmRe.MatchString(sl.ClosesAt) {
				return nil, fieldErr(sf, "INVALID_TIME", "use HH:MM, 00:00 to 23:59")
			}
			o, c := minutes(sl.OpensAt), minutes(sl.ClosesAt)
			if o == c {
				return nil, fieldErr(sf, "EMPTY_WINDOW", "opening and closing times must differ")
			}
			day = append(day, slot{day: d.DayOfWeek, opens: o, closes: c})
		}
		slices.SortFunc(day, func(a, b slot) int { return a.opens - b.opens })
		for j := range day {
			end := day[j].closes
			if day[j].overnight() {
				if j != len(day)-1 {
					return nil, fieldErr(f+".slots", "OVERLAP", "only the last window of a day may run past midnight")
				}
				end = 24 * 60
			}
			if j+1 < len(day) && day[j+1].opens < end {
				return nil, fieldErr(f+".slots", "OVERLAP", "windows must not overlap")
			}
		}
		out = append(out, day...)
	}
	return out, nil
}

func minutes(hhmm string) int {
	var h, m int
	_, _ = fmt.Sscanf(hhmm, "%d:%d", &h, &m)
	return h*60 + m
}

// SetHours replaces the weekly hours (owner, If-Match on the restaurant version).
func (s *service) SetHours(ctx context.Context, userID, restaurantID uuid.UUID, ifMatch int, week []DaySlots) (PartnerRestaurant, error) {
	slots, err := parseWeek(week)
	if err != nil {
		return PartnerRestaurant{}, err
	}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		m, err := s.operator(ctx, tx, userID, restaurantID, true)
		if err != nil {
			return err
		}
		if err := requireOwner(m); err != nil {
			return err
		}
		if err := checkVersion(m, ifMatch); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM restaurant_operating_hours WHERE restaurant_id = $1`, restaurantID); err != nil {
			return err
		}
		for _, sl := range slots {
			if _, err := tx.Exec(ctx, `INSERT INTO restaurant_operating_hours (id, restaurant_id, day_of_week, opens_at, closes_at)
				VALUES ($1, $2, $3, $4::time, $5::time)`, s.deps.IDs.NewID(), restaurantID, sl.day, hhmm(sl.opens), hhmm(sl.closes)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE restaurants SET version = version + 1 WHERE id = $1`, restaurantID)
		return err
	})
	if err != nil {
		return PartnerRestaurant{}, err
	}
	return s.PartnerRestaurant(ctx, userID, restaurantID)
}

// goLiveGaps lists what stops an outlet from taking orders (doc 05 §2.5).
func goLiveGaps(ctx context.Context, q db.Querier, restaurantID uuid.UUID, now time.Time) ([]string, error) {
	var (
		validUntil *time.Time
		hours      int
		bestItems  int
	)
	if err := q.QueryRow(ctx, `SELECT r.fssai_valid_until,
		       (SELECT count(*) FROM restaurant_operating_hours WHERE restaurant_id = r.id),
		       coalesce((SELECT max(n) FROM (SELECT count(*) n FROM menu_items mi
		                   JOIN menu_categories mc ON mc.id = mi.category_id
		                  WHERE mi.restaurant_id = r.id AND mi.archived_at IS NULL AND mc.archived_at IS NULL
		                    AND mc.is_active AND (mi.is_available OR mi.unavailable_until <= $2)
		                  GROUP BY mi.category_id) per_category), 0)
		  FROM restaurants r WHERE r.id = $1`, restaurantID, now).Scan(&validUntil, &hours, &bestItems); err != nil {
		return nil, err
	}
	var gaps []string
	if validUntil == nil || !validUntil.After(now) {
		gaps = append(gaps, "FSSAI_EXPIRED")
	}
	if hours == 0 {
		gaps = append(gaps, "OPERATING_HOURS")
	}
	if bestItems < goLiveMinItems {
		gaps = append(gaps, "MENU_MIN_ITEMS")
	}
	return gaps, nil
}

// Open starts taking orders. A suspended outlet cannot open; a live one must meet the go-live
// checklist. Opening also clears a pause.
func (s *service) Open(ctx context.Context, userID, restaurantID uuid.UUID) error {
	now := s.deps.Clock.Now()
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		m, err := s.operator(ctx, tx, userID, restaurantID, true)
		if err != nil {
			return err
		}
		if m.status == StatusSuspended {
			return apperr.Forbidden(apperr.CodeForbidden, "This outlet is suspended. Contact Rovo support.")
		}
		gaps, err := goLiveGaps(ctx, tx, restaurantID, now)
		if err != nil {
			return err
		}
		if len(gaps) > 0 {
			return apperr.Unprocessable(apperr.CodeKYCIncomplete, "Finish the go-live checklist before you open.").With("missing", gaps)
		}
		_, err = tx.Exec(ctx, `UPDATE restaurants SET accepting_orders = true, paused_until = NULL, pause_reason = NULL,
			paused_by_user_id = NULL, consecutive_missed_orders = 0 WHERE id = $1`, restaurantID)
		return err
	})
}

// Close stops taking orders until the outlet opens again.
func (s *service) Close(ctx context.Context, userID, restaurantID uuid.UUID) error {
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := s.operator(ctx, tx, userID, restaurantID, true); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE restaurants SET accepting_orders = false, paused_until = NULL, pause_reason = NULL,
			paused_by_user_id = NULL WHERE id = $1`, restaurantID)
		return err
	})
}

// Pause stops new orders for 15, 30 or 60 minutes, or until resumed (minutes nil).
func (s *service) Pause(ctx context.Context, userID, restaurantID uuid.UUID, minutes *int, reason string) (*time.Time, error) {
	if minutes != nil && *minutes != 15 && *minutes != 30 && *minutes != partnerPauseMaxMinutes {
		return nil, fieldErr("durationMinutes", "INVALID_ENUM", "must be 15, 30, 60 or null")
	}
	if !slices.Contains(partnerPauseReasons, reason) {
		return nil, fieldErr("reasonCode", "INVALID_ENUM", "must be one of "+strings.Join(partnerPauseReasons, ", "))
	}
	now := s.deps.Clock.Now()
	var until *time.Time
	if minutes != nil {
		u := now.Add(time.Duration(*minutes) * time.Minute)
		until = &u
	}
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		m, err := s.operator(ctx, tx, userID, restaurantID, true)
		if err != nil {
			return err
		}
		if m.status != StatusActive {
			return apperr.Forbidden(apperr.CodeForbidden, "This outlet is suspended. Contact Rovo support.")
		}
		// Paused "until resumed" is stored as accepting_orders = false with the reason kept, so
		// the outlet stays closed until someone resumes it.
		_, err = tx.Exec(ctx, `UPDATE restaurants SET pause_reason = $2, paused_by_user_id = $3,
			paused_until = $4, accepting_orders = CASE WHEN $4::timestamptz IS NULL THEN false ELSE accepting_orders END
			WHERE id = $1`, restaurantID, reason, userID, until)
		return err
	})
	return until, err
}

// Resume clears any pause, including auto-pauses, and takes orders again.
func (s *service) Resume(ctx context.Context, userID, restaurantID uuid.UUID) error {
	return s.Open(ctx, userID, restaurantID)
}

// restrictedTerm returns the first word in text that names a product Rovo does not carry
// (alcohol and tobacco, doc 05 §3.4), or "".
func restrictedTerm(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r < 'a' || r > 'z'
	})
	for _, w := range words {
		if restrictedTerms[w] {
			return w
		}
	}
	return ""
}

var restrictedTerms = map[string]bool{
	"beer": true, "beers": true, "wine": true, "wines": true, "whisky": true, "whiskey": true, "vodka": true,
	"rum": true, "gin": true, "brandy": true, "tequila": true, "liquor": true, "alcohol": true, "alcoholic": true,
	"toddy": true, "arrack": true, "cigarette": true, "cigarettes": true, "cigar": true, "cigars": true,
	"tobacco": true, "gutka": true, "gutkha": true, "hookah": true, "vape": true, "bidi": true, "beedi": true,
}

// jsonRaw is a small helper for audit diffs.
func jsonRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
