package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Admin setup of cities, localities and zones (E03-S01, doc 16 §8-9, doc 11 §2.6). Ops and super
// admins act within their city scope; creating a city and changing its status are super only.
// Every change is audited in the same transaction. Zone polygons arrive as GeoJSON (pasted from
// QGIS or geojson.io in V1) and are checked and normalised on the server (doc 16 §8.2).

// geoAdminRoles may manage geography.
var geoAdminRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps}

var (
	cityCodeRe     = regexp.MustCompile(`^[A-Z]{3,8}$`)
	citySlugRe     = regexp.MustCompile(`^[a-z0-9-]{2,40}$`)
	localitySlugRe = regexp.MustCompile(`^[a-z0-9-]{2,60}$`)
	zoneCodeRe     = regexp.MustCompile(`^[A-Z0-9-]{2,20}$`)
	gstStateRe     = regexp.MustCompile(`^[0-9]{2}$`)
	pinCodeRe      = regexp.MustCompile(`^[1-9][0-9]{5}$`)
)

// City and zone statuses.
var (
	cityStatuses   = []string{"PLANNED", "LIVE", "PAUSED", "RETIRED"}
	pauseReasons   = []string{"RAIN", "RIDER_SHORTAGE", "LAW_AND_ORDER", "FESTIVAL", "TECHNICAL", "OTHER"}
	supportedLangs = []string{"en", "te"}
)

// Geometry limits (doc 16 §8.2).
const (
	cityRadiusM       = 50_000 // every vertex and locality centroid within this of the city centroid
	maxZoneVertices   = 2000
	minZoneAreaM2     = 250_000     // 0.25 km²
	maxZoneAreaM2     = 500_000_000 // 500 km²
	overlapToleranceM = 1000        // m² of shared area allowed between active zones (shared edges)
	maxPause          = 7 * 24 * time.Hour
	maxAdminLocality  = 500
)

// AdminCity is the admin view of a city (schema AdminCity).
type AdminCity struct {
	ID           uuid.UUID         `json:"id"`
	Code         string            `json:"code"`
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	NameI18n     map[string]string `json:"nameI18n"`
	StateName    string            `json:"stateName"`
	GSTStateCode string            `json:"gstStateCode"`
	Timezone     string            `json:"timezone"`
	Status       string            `json:"status"`
	Centroid     pgeo.Point        `json:"centroid"`
	LaunchedAt   *time.Time        `json:"launchedAt"`
	ActiveZones  int               `json:"activeZones"`
	Localities   int               `json:"localities"`
	HasFeeConfig bool              `json:"hasFeeConfig"`
	Version      int               `json:"version"`
}

// AdminLocality is the admin view of a locality (schema AdminLocality).
type AdminLocality struct {
	ID            uuid.UUID         `json:"id"`
	CityID        uuid.UUID         `json:"cityId"`
	Slug          string            `json:"slug"`
	Name          string            `json:"name"`
	NameI18n      map[string]string `json:"nameI18n"`
	SearchAliases []string          `json:"searchAliases"`
	PinCodes      []string          `json:"pinCodes"`
	Centroid      pgeo.Point        `json:"centroid"`
	IsActive      bool              `json:"isActive"`
	Version       int               `json:"version"`
}

// AdminZone is the admin view of a zone (schema AdminZone).
type AdminZone struct {
	ID               uuid.UUID         `json:"id"`
	CityID           uuid.UUID         `json:"cityId"`
	Code             string            `json:"code"`
	Name             string            `json:"name"`
	NameI18n         map[string]string `json:"nameI18n"`
	Status           string            `json:"status"`
	Priority         int               `json:"priority"`
	Geometry         json.RawMessage   `json:"geometry"`
	AreaKm2          float64           `json:"areaKm2"`
	Vertices         int               `json:"vertices"`
	Paused           bool              `json:"paused"`
	PausedUntil      *time.Time        `json:"pausedUntil"`
	PauseReason      *string           `json:"pauseReason"`
	PauseMessageI18n map[string]string `json:"pauseMessageI18n"`
	HasFeeConfig     bool              `json:"hasFeeConfig"`
	ActiveOutlets    int               `json:"activeOutlets"`
	Version          int               `json:"version"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	// OutletChanges lists restaurants whose zone this save moved; set only on a write.
	OutletChanges []OutletChange `json:"outletChanges,omitempty"`
}

// OutletChange is a restaurant whose covering zone a zone change would move.
type OutletChange struct {
	RestaurantID uuid.UUID  `json:"restaurantId"`
	Name         string     `json:"name"`
	Status       string     `json:"status"`
	FromZoneID   *uuid.UUID `json:"fromZoneId"`
	ToZoneID     *uuid.UUID `json:"toZoneId"`
}

// ---- inputs ----

// CityCreate is the body of POST /admin/cities.
type CityCreate struct {
	Code         string            `json:"code"`
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	NameI18n     map[string]string `json:"nameI18n"`
	StateName    string            `json:"stateName"`
	GSTStateCode string            `json:"gstStateCode"`
	Timezone     string            `json:"timezone"`
	Centroid     *pgeo.Point       `json:"centroid"`
}

// CityPatch is the body of PATCH /admin/cities/{id}.
type CityPatch struct {
	Name     *string            `json:"name"`
	NameI18n *map[string]string `json:"nameI18n"`
	Status   *string            `json:"status"`
}

// LocalityInput is the body of POST and PATCH /admin/localities. On PATCH every field is optional.
type LocalityInput struct {
	CityID        *uuid.UUID         `json:"cityId"`
	Name          *string            `json:"name"`
	NameI18n      *map[string]string `json:"nameI18n"`
	Slug          *string            `json:"slug"`
	SearchAliases *[]string          `json:"searchAliases"`
	PinCodes      *[]string          `json:"pinCodes"`
	Centroid      *pgeo.Point        `json:"centroid"`
	IsActive      *bool              `json:"isActive"`
}

// ZoneInput is the body of POST /admin/zones and PUT /admin/zones/{id}.
type ZoneInput struct {
	CityID              *uuid.UUID        `json:"cityId"`
	Code                string            `json:"code"`
	Name                string            `json:"name"`
	NameI18n            map[string]string `json:"nameI18n"`
	Priority            *int              `json:"priority"`
	Geometry            json.RawMessage   `json:"geometry"`
	ConfirmOutletImpact bool              `json:"confirmOutletImpact"`
}

// ZonePause is the body of POST /admin/zones/{id}/pause.
type ZonePause struct {
	ReasonCode  string            `json:"reasonCode"`
	PausedUntil time.Time         `json:"pausedUntil"`
	MessageI18n map[string]string `json:"messageI18n"`
}

// ---- shared helpers ----

func geoAdmin(p *auth.Principal) error {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(geoAdminRoles...) {
		return apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	return nil
}

func superOnly(p *auth.Principal, what string) error {
	if !p.HasRole(auth.RoleAdminSuper) {
		return apperr.Forbidden(apperr.CodeForbidden, "Only a super admin can "+what+".")
	}
	return nil
}

func field(name, code, detail string) apperr.FieldError {
	return apperr.FieldError{Field: name, Code: code, Detail: detail}
}

func checkText(fields *[]apperr.FieldError, name, v string, minLen, maxLen int) {
	n := utf8.RuneCountInString(strings.TrimSpace(v))
	if n < minLen || n > maxLen {
		*fields = append(*fields, field(name, "LENGTH", fmt.Sprintf("must be %d to %d characters", minLen, maxLen)))
	}
}

func checkI18n(fields *[]apperr.FieldError, name string, m map[string]string) {
	for k, v := range m {
		if !slices.Contains(supportedLangs, k) {
			*fields = append(*fields, field(name+"."+k, "UNSUPPORTED_LOCALE", "only en and te are supported"))
			continue
		}
		checkText(fields, name+"."+k, v, 1, 120)
	}
}

func cleanI18n(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v = strings.TrimSpace(v); v != "" {
			out[k] = v
		}
	}
	return out
}

func jsonOf(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

func change(from, to any) map[string]any { return map[string]any{"from": from, "to": to} }

// audit records one admin change in tx. A missing audit module (unit wiring) is skipped.
func (s *service) audit(ctx context.Context, tx pgx.Tx, p *auth.Principal, cityID uuid.UUID, action, resType string,
	resID uuid.UUID, reason string, changes map[string]any) error {
	audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return nil
	}
	roles := make([]string, len(p.Roles))
	for i, r := range p.Roles {
		roles[i] = string(r)
	}
	return audit.Record(ctx, tx, adminaudit.Entry{
		OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
		SessionID: p.SessionID, RequestID: obs.RequestID(ctx), CityID: cityID, Action: action,
		ResourceType: resType, ResourceID: resID, Outcome: adminaudit.OutcomeSuccess, Reason: reason,
		Changes: jsonOf(changes), RetentionClass: adminaudit.RetentionOps2Y,
	})
}

// stepUpChecker is the part of identity.Service geo needs; identity imports users, which imports
// geo, so geo cannot import identity.
type stepUpChecker interface {
	RequireStepUp(ctx context.Context, p *auth.Principal) error
}

func (s *service) requireStepUp(ctx context.Context, p *auth.Principal) error {
	ident, ok := s.deps.Service(app.ServiceIdentity).(stepUpChecker)
	if !ok {
		return apperr.Unavailable("", "Sign-in service unavailable.")
	}
	return ident.RequireStepUp(ctx, p)
}

func versionCheck(current, want int) error {
	if current != want {
		return apperr.PreconditionFailed(current)
	}
	return nil
}

// ---- cities ----

const adminCityColumns = `c.id, c.code, c.slug, c.name, c.name_i18n, c.state_name, c.gst_state_code, c.timezone, c.status,
	ST_Y(c.centroid::geometry), ST_X(c.centroid::geometry), c.launched_at, c.version,
	(SELECT count(*) FROM zones z WHERE z.city_id = c.id AND z.status = 'ACTIVE'),
	(SELECT count(*) FROM localities l WHERE l.city_id = c.id),
	EXISTS (SELECT 1 FROM fee_configs f WHERE f.city_id = c.id AND f.status = 'APPROVED'
	        AND f.effective_from <= $1 AND (f.effective_to IS NULL OR f.effective_to > $1))`

func scanCity(row pgx.Row) (AdminCity, error) {
	var c AdminCity
	var i18n []byte
	err := row.Scan(&c.ID, &c.Code, &c.Slug, &c.Name, &i18n, &c.StateName, &c.GSTStateCode, &c.Timezone, &c.Status,
		&c.Centroid.Lat, &c.Centroid.Lng, &c.LaunchedAt, &c.Version, &c.ActiveZones, &c.Localities, &c.HasFeeConfig)
	c.NameI18n = map[string]string{}
	_ = json.Unmarshal(i18n, &c.NameI18n)
	return c, err
}

// AdminCities lists the cities in the admin's scope.
func (s *service) AdminCities(ctx context.Context, p *auth.Principal) ([]AdminCity, error) {
	if err := geoAdmin(p); err != nil {
		return nil, err
	}
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+adminCityColumns+` FROM cities c ORDER BY (c.status = 'LIVE') DESC, c.name`,
		s.deps.Clock.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminCity{}
	for rows.Next() {
		c, err := scanCity(rows)
		if err != nil {
			return nil, err
		}
		if p.InCityScope(c.ID) {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (s *service) loadCity(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID) (AdminCity, error) {
	c, err := scanCity(q.QueryRow(ctx, `SELECT `+adminCityColumns+` FROM cities c WHERE c.id = $2`, s.deps.Clock.Now(), id))
	if db.IsNoRows(err) || (err == nil && !p.InCityScope(c.ID)) {
		return AdminCity{}, apperr.NotFound("City not found.")
	}
	return c, err
}

// AdminCreateCity adds a PLANNED city (super only, doc 16 §9 step 1).
func (s *service) AdminCreateCity(ctx context.Context, p *auth.Principal, in CityCreate) (AdminCity, error) {
	if err := geoAdmin(p); err != nil {
		return AdminCity{}, err
	}
	if err := superOnly(p, "add a city"); err != nil {
		return AdminCity{}, err
	}
	var fields []apperr.FieldError
	if !cityCodeRe.MatchString(in.Code) {
		fields = append(fields, field("code", "PATTERN", "must be 3 to 8 capital letters"))
	}
	if !citySlugRe.MatchString(in.Slug) {
		fields = append(fields, field("slug", "PATTERN", "must be 2 to 40 lower-case letters, digits or dashes"))
	}
	checkText(&fields, "name", in.Name, 2, 80)
	checkI18n(&fields, "nameI18n", in.NameI18n)
	checkText(&fields, "stateName", in.StateName, 2, 80)
	if !gstStateRe.MatchString(in.GSTStateCode) {
		fields = append(fields, field("gstStateCode", "PATTERN", "must be two digits"))
	}
	if in.Timezone == "" {
		in.Timezone = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil || !strings.Contains(in.Timezone, "/") {
		fields = append(fields, field("timezone", "INVALID", "must be an IANA time zone such as Asia/Kolkata"))
	}
	if in.Centroid == nil {
		fields = append(fields, field("centroid", "REQUIRED", "is required"))
	} else if !in.Centroid.Valid() {
		fields = append(fields, field("centroid", "INVALID_LOCATION", "is not a valid location"))
	}
	if len(fields) > 0 {
		return AdminCity{}, apperr.Validation(fields...)
	}
	id := uuid.New()
	var out AdminCity
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO cities (id, code, slug, name, name_i18n, state_name, gst_state_code, timezone, centroid)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8, ST_SetSRID(ST_MakePoint($9,$10),4326)::geography)`,
			id, in.Code, in.Slug, strings.TrimSpace(in.Name), jsonOf(cleanI18n(in.NameI18n)), strings.TrimSpace(in.StateName),
			in.GSTStateCode, in.Timezone, in.Centroid.Lng, in.Centroid.Lat)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "A city with this code or slug already exists.")
		}
		if err != nil {
			return err
		}
		if out, err = s.loadCity(ctx, tx, p, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, p, id, "city.create", "city", id, "", map[string]any{"code": in.Code, "name": out.Name})
	})
	return out, err
}

// AdminUpdateCity renames a city or changes its status. A status change is super only, needs a
// recent step-up, and LIVE needs an active zone and an approved fee config (doc 16 §9).
func (s *service) AdminUpdateCity(ctx context.Context, p *auth.Principal, id uuid.UUID, version int, in CityPatch) (AdminCity, error) {
	if err := geoAdmin(p); err != nil {
		return AdminCity{}, err
	}
	var fields []apperr.FieldError
	if in.Name == nil && in.NameI18n == nil && in.Status == nil {
		return AdminCity{}, apperr.Validation(field("body", "EMPTY", "nothing to change"))
	}
	if in.Name != nil {
		checkText(&fields, "name", *in.Name, 2, 80)
	}
	if in.NameI18n != nil {
		checkI18n(&fields, "nameI18n", *in.NameI18n)
	}
	if in.Status != nil && !slices.Contains(cityStatuses, *in.Status) {
		fields = append(fields, field("status", "ENUM", "must be PLANNED, LIVE, PAUSED or RETIRED"))
	}
	if len(fields) > 0 {
		return AdminCity{}, apperr.Validation(fields...)
	}
	if in.Status != nil {
		if err := superOnly(p, "change a city's status"); err != nil {
			return AdminCity{}, err
		}
		if err := s.requireStepUp(ctx, p); err != nil {
			return AdminCity{}, err
		}
	}
	var out AdminCity
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM cities WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		before, err := s.loadCity(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if err := versionCheck(before.Version, version); err != nil {
			return err
		}
		changes := map[string]any{}
		name, i18n, status := before.Name, before.NameI18n, before.Status
		if in.Name != nil && strings.TrimSpace(*in.Name) != name {
			changes["name"] = change(name, strings.TrimSpace(*in.Name))
			name = strings.TrimSpace(*in.Name)
		}
		if in.NameI18n != nil {
			changes["nameI18n"] = change(i18n, cleanI18n(*in.NameI18n))
			i18n = cleanI18n(*in.NameI18n)
		}
		if in.Status != nil && *in.Status != status {
			if *in.Status == "LIVE" {
				var missing []string
				if before.ActiveZones == 0 {
					missing = append(missing, "ACTIVE_ZONE")
				}
				if !before.HasFeeConfig {
					missing = append(missing, "FEE_CONFIG")
				}
				if len(missing) > 0 {
					return apperr.Unprocessable(apperr.CodeValidationFailed,
						"This city is not ready to go live.").With("missing", missing)
				}
			}
			changes["status"] = change(status, *in.Status)
			status = *in.Status
		}
		if _, err := tx.Exec(ctx, `UPDATE cities SET name = $2, name_i18n = $3, status = $4, version = version + 1,
			launched_at = CASE WHEN $4 = 'LIVE' AND launched_at IS NULL THEN $5 ELSE launched_at END WHERE id = $1`,
			id, name, jsonOf(i18n), status, s.deps.Clock.Now()); err != nil {
			return err
		}
		if out, err = s.loadCity(ctx, tx, p, id); err != nil {
			return err
		}
		action := "city.update"
		if _, ok := changes["status"]; ok {
			action = "city.status"
		}
		return s.audit(ctx, tx, p, id, action, "city", id, "", changes)
	})
	return out, err
}

// ---- localities ----

const adminLocalityColumns = `id, city_id, slug, name, name_i18n, search_aliases, pin_codes,
	ST_Y(centroid::geometry), ST_X(centroid::geometry), is_active, version`

func scanLocality(row pgx.Row) (AdminLocality, error) {
	var l AdminLocality
	var i18n []byte
	err := row.Scan(&l.ID, &l.CityID, &l.Slug, &l.Name, &i18n, &l.SearchAliases, &l.PinCodes,
		&l.Centroid.Lat, &l.Centroid.Lng, &l.IsActive, &l.Version)
	l.NameI18n = map[string]string{}
	_ = json.Unmarshal(i18n, &l.NameI18n)
	if l.SearchAliases == nil {
		l.SearchAliases = []string{}
	}
	if l.PinCodes == nil {
		l.PinCodes = []string{}
	}
	return l, err
}

// AdminLocalities lists every locality of a city, active or not, filtered by q.
func (s *service) AdminLocalities(ctx context.Context, p *auth.Principal, cityID uuid.UUID, q string) ([]AdminLocality, error) {
	if err := geoAdmin(p); err != nil {
		return nil, err
	}
	if !p.InCityScope(cityID) {
		return nil, apperr.NotFound("City not found.")
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if len(q) > 60 {
		q = q[:60]
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+adminLocalityColumns+` FROM localities
		WHERE city_id = $1 AND ($2 = '' OR lower(name) LIKE $3 OR lower(name_i18n::text) LIKE $3 OR $2 = ANY(pin_codes)
		       OR EXISTS (SELECT 1 FROM unnest(search_aliases) a WHERE lower(a) LIKE $3))
		ORDER BY sort_order, name LIMIT $4`, cityID, q, like, maxAdminLocality)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminLocality{}
	for rows.Next() {
		l, err := scanLocality(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *service) loadLocality(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID) (AdminLocality, error) {
	l, err := scanLocality(q.QueryRow(ctx, `SELECT `+adminLocalityColumns+` FROM localities WHERE id = $1`, id))
	if db.IsNoRows(err) || (err == nil && !p.InCityScope(l.CityID)) {
		return AdminLocality{}, apperr.NotFound("Locality not found.")
	}
	return l, err
}

func cleanList(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// validLocality checks the merged locality (create or patch).
func validLocality(l AdminLocality) []apperr.FieldError {
	var fields []apperr.FieldError
	checkText(&fields, "name", l.Name, 2, 80)
	checkI18n(&fields, "nameI18n", l.NameI18n)
	if !localitySlugRe.MatchString(l.Slug) {
		fields = append(fields, field("slug", "PATTERN", "must be 2 to 60 lower-case letters, digits or dashes"))
	}
	if len(l.SearchAliases) > 20 {
		fields = append(fields, field("searchAliases", "TOO_MANY", "at most 20 aliases"))
	}
	for i, a := range l.SearchAliases {
		checkText(&fields, fmt.Sprintf("searchAliases[%d]", i), a, 2, 60)
	}
	if len(l.PinCodes) > 10 {
		fields = append(fields, field("pinCodes", "TOO_MANY", "at most 10 PIN codes"))
	}
	for i, pc := range l.PinCodes {
		if !pinCodeRe.MatchString(pc) {
			fields = append(fields, field(fmt.Sprintf("pinCodes[%d]", i), "PATTERN", "must be a 6-digit PIN code"))
		}
	}
	if !l.Centroid.Valid() {
		fields = append(fields, field("centroid", "INVALID_LOCATION", "is not a valid location"))
	}
	return fields
}

// nearCity rejects a point more than cityRadiusM from the city centroid (catches flipped lat/lng).
func (s *service) nearCity(ctx context.Context, q db.Querier, cityID uuid.UUID, pt pgeo.Point, name string) error {
	var near bool
	err := q.QueryRow(ctx, `SELECT ST_DWithin(centroid, ST_SetSRID(ST_MakePoint($2,$3),4326)::geography, $4)
		FROM cities WHERE id = $1`, cityID, pt.Lng, pt.Lat, cityRadiusM).Scan(&near)
	if err != nil {
		return err
	}
	if !near {
		return apperr.Validation(field(name, "OUTSIDE_CITY", "must be within 50 km of the city centre"))
	}
	return nil
}

func applyLocality(l *AdminLocality, in LocalityInput) {
	if in.Name != nil {
		l.Name = strings.TrimSpace(*in.Name)
	}
	if in.NameI18n != nil {
		l.NameI18n = cleanI18n(*in.NameI18n)
	}
	if in.Slug != nil {
		l.Slug = strings.TrimSpace(*in.Slug)
	}
	if in.SearchAliases != nil {
		l.SearchAliases = cleanList(*in.SearchAliases)
	}
	if in.PinCodes != nil {
		l.PinCodes = cleanList(*in.PinCodes)
	}
	if in.Centroid != nil {
		l.Centroid = *in.Centroid
	}
	if in.IsActive != nil {
		l.IsActive = *in.IsActive
	}
}

// AdminCreateLocality adds a locality to a city.
func (s *service) AdminCreateLocality(ctx context.Context, p *auth.Principal, in LocalityInput) (AdminLocality, error) {
	if err := geoAdmin(p); err != nil {
		return AdminLocality{}, err
	}
	var missing []apperr.FieldError
	for name, set := range map[string]bool{"cityId": in.CityID != nil, "name": in.Name != nil, "slug": in.Slug != nil, "centroid": in.Centroid != nil} {
		if !set {
			missing = append(missing, field(name, "REQUIRED", "is required"))
		}
	}
	if len(missing) > 0 {
		slices.SortFunc(missing, func(a, b apperr.FieldError) int { return strings.Compare(a.Field, b.Field) })
		return AdminLocality{}, apperr.Validation(missing...)
	}
	l := AdminLocality{ID: uuid.New(), CityID: *in.CityID, NameI18n: map[string]string{}, SearchAliases: []string{}, PinCodes: []string{}, IsActive: true}
	applyLocality(&l, in)
	if fields := validLocality(l); len(fields) > 0 {
		return AdminLocality{}, apperr.Validation(fields...)
	}
	if !p.InCityScope(l.CityID) {
		return AdminLocality{}, apperr.NotFound("City not found.")
	}
	var out AdminLocality
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := s.loadCity(ctx, tx, p, l.CityID); err != nil {
			return err
		}
		if err := s.nearCity(ctx, tx, l.CityID, l.Centroid, "centroid"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO localities (id, city_id, slug, name, name_i18n, search_aliases, pin_codes, centroid, is_active)
			VALUES ($1,$2,$3,$4,$5,$6,$7, ST_SetSRID(ST_MakePoint($8,$9),4326)::geography, $10)`,
			l.ID, l.CityID, l.Slug, l.Name, jsonOf(l.NameI18n), l.SearchAliases, l.PinCodes, l.Centroid.Lng, l.Centroid.Lat, l.IsActive)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "This city already has a locality with that slug.")
		}
		if err != nil {
			return err
		}
		if out, err = s.loadLocality(ctx, tx, p, l.ID); err != nil {
			return err
		}
		return s.audit(ctx, tx, p, l.CityID, "locality.create", "locality", l.ID, "", map[string]any{"name": l.Name, "slug": l.Slug})
	})
	return out, err
}

// AdminUpdateLocality changes a locality.
func (s *service) AdminUpdateLocality(ctx context.Context, p *auth.Principal, id uuid.UUID, version int, in LocalityInput) (AdminLocality, error) {
	if err := geoAdmin(p); err != nil {
		return AdminLocality{}, err
	}
	if in.CityID != nil {
		return AdminLocality{}, apperr.Validation(field("cityId", "READ_ONLY", "a locality cannot move to another city"))
	}
	var out AdminLocality
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM localities WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		before, err := s.loadLocality(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if err := versionCheck(before.Version, version); err != nil {
			return err
		}
		after := before
		after.NameI18n = maps.Clone(before.NameI18n)
		applyLocality(&after, in)
		if fields := validLocality(after); len(fields) > 0 {
			return apperr.Validation(fields...)
		}
		if in.Centroid != nil {
			if err := s.nearCity(ctx, tx, after.CityID, after.Centroid, "centroid"); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE localities SET slug = $2, name = $3, name_i18n = $4, search_aliases = $5, pin_codes = $6,
			centroid = ST_SetSRID(ST_MakePoint($7,$8),4326)::geography, is_active = $9, version = version + 1 WHERE id = $1`,
			id, after.Slug, after.Name, jsonOf(after.NameI18n), after.SearchAliases, after.PinCodes,
			after.Centroid.Lng, after.Centroid.Lat, after.IsActive)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "This city already has a locality with that slug.")
		}
		if err != nil {
			return err
		}
		if out, err = s.loadLocality(ctx, tx, p, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, p, after.CityID, "locality.update", "locality", id, "",
			map[string]any{"before": before, "after": out})
	})
	return out, err
}
