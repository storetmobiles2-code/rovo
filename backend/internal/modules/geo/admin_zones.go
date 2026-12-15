package geo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// Zone administration (doc 16 §8): create and edit polygons, activate, deactivate, pause and
// resume. A zone starts as DRAFT. Only ACTIVE zones decide serviceability, so the overlap check
// and the outlet re-assignment run when a zone is (or becomes) ACTIVE.

const adminZoneColumns = `z.id, z.city_id, z.code, z.name, z.name_i18n, z.status, z.priority,
	ST_AsGeoJSON(z.boundary, 6), ST_Area(z.boundary::geography), ST_NPoints(z.boundary),
	z.paused_until, z.pause_reason, z.pause_message_i18n, z.version, z.updated_at,
	EXISTS (SELECT 1 FROM fee_configs f WHERE f.city_id = z.city_id AND (f.zone_id = z.id OR f.zone_id IS NULL)
	        AND f.status = 'APPROVED' AND f.effective_from <= $1 AND (f.effective_to IS NULL OR f.effective_to > $1)),
	(SELECT count(*) FROM restaurants r WHERE r.zone_id = z.id AND r.status = 'ACTIVE')`

func (s *service) scanZone(row pgx.Row) (AdminZone, error) {
	var (
		z         AdminZone
		geom      string
		i18n, msg []byte
		areaM2    float64
	)
	err := row.Scan(&z.ID, &z.CityID, &z.Code, &z.Name, &i18n, &z.Status, &z.Priority, &geom, &areaM2, &z.Vertices,
		&z.PausedUntil, &z.PauseReason, &msg, &z.Version, &z.UpdatedAt, &z.HasFeeConfig, &z.ActiveOutlets)
	if err != nil {
		return AdminZone{}, err
	}
	z.Geometry = json.RawMessage(geom)
	z.AreaKm2 = float64(int(areaM2/10_000+0.5)) / 100 // km², two decimals
	z.NameI18n, z.PauseMessageI18n = map[string]string{}, map[string]string{}
	_ = json.Unmarshal(i18n, &z.NameI18n)
	_ = json.Unmarshal(msg, &z.PauseMessageI18n)
	z.Paused = z.PausedUntil != nil && z.PausedUntil.After(s.deps.Clock.Now())
	return z, nil
}

// AdminZones lists a city's zones with their polygons.
func (s *service) AdminZones(ctx context.Context, p *auth.Principal, cityID uuid.UUID) ([]AdminZone, error) {
	if err := geoAdmin(p); err != nil {
		return nil, err
	}
	if !p.InCityScope(cityID) {
		return nil, apperr.NotFound("City not found.")
	}
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+adminZoneColumns+` FROM zones z WHERE z.city_id = $2
		ORDER BY (z.status = 'ACTIVE') DESC, z.code`, s.deps.Clock.Now(), cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminZone{}
	for rows.Next() {
		z, err := s.scanZone(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

func (s *service) loadZone(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID) (AdminZone, error) {
	z, err := s.scanZone(q.QueryRow(ctx, `SELECT `+adminZoneColumns+` FROM zones z WHERE z.id = $2`, s.deps.Clock.Now(), id))
	if db.IsNoRows(err) || (err == nil && !p.InCityScope(z.CityID)) {
		return AdminZone{}, apperr.NotFound("Zone not found.")
	}
	return z, err
}

func geometryErr(detail string) *apperr.Error {
	return apperr.Unprocessable(apperr.CodeZoneGeometryInvalid, detail)
}

// polygonGeoJSON accepts a GeoJSON Polygon or MultiPolygon, or a Feature or single-feature
// FeatureCollection wrapping one (what geojson.io and QGIS export), and returns the geometry.
func polygonGeoJSON(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, apperr.Validation(field("geometry", "REQUIRED", "is required"))
	}
	var head struct {
		Type     string            `json:"type"`
		Geometry json.RawMessage   `json:"geometry"`
		Features []json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, geometryErr("The polygon is not valid GeoJSON.")
	}
	switch head.Type {
	case "Polygon", "MultiPolygon":
		return raw, nil
	case "Feature":
		return polygonGeoJSON(head.Geometry)
	case "FeatureCollection":
		if len(head.Features) != 1 {
			return nil, geometryErr("Paste one shape at a time: this file has " + fmt.Sprint(len(head.Features)) + ".")
		}
		return polygonGeoJSON(head.Features[0])
	}
	return nil, geometryErr("The shape must be a Polygon or MultiPolygon.")
}

// checkGeometry validates a zone polygon for a city and returns it normalised as GeoJSON
// (doc 16 §8.2): readable, inside the city's 50 km area, valid, at most 2,000 vertices, between
// 0.25 and 500 km², then made a MultiPolygon with counter-clockwise rings on a 1e-6° grid.
func (s *service) checkGeometry(ctx context.Context, cityID uuid.UUID, raw json.RawMessage) (string, error) {
	g, err := polygonGeoJSON(raw)
	if err != nil {
		return "", err
	}
	var (
		valid, normValid, empty bool
		reason, norm            string
		vertices                int
		areaM2, farM            float64
	)
	err = s.deps.Pool.QueryRow(ctx, `WITH raw AS (SELECT ST_SetSRID(ST_GeomFromGeoJSON($1), 4326) AS g),
		norm AS (SELECT ST_Multi(ST_ForcePolygonCCW(ST_SnapToGrid(raw.g, 0.000001))) AS g FROM raw)
		SELECT ST_IsEmpty(raw.g), ST_IsValid(raw.g), ST_IsValidReason(raw.g), ST_IsValid(norm.g), ST_NPoints(raw.g),
		       coalesce(ST_Area(norm.g::geography), 0),
		       coalesce((SELECT max(ST_Distance((dp).geom::geography, c.centroid)) FROM ST_DumpPoints(raw.g) dp), 0),
		       ST_AsGeoJSON(norm.g, 6)
		FROM raw, norm, cities c WHERE c.id = $2`, string(g), cityID).
		Scan(&empty, &valid, &reason, &normValid, &vertices, &areaM2, &farM, &norm)
	if db.IsNoRows(err) {
		return "", apperr.NotFound("City not found.")
	}
	if _, isPg := db.PgError(err); isPg {
		return "", geometryErr("The polygon could not be read. Check that it is GeoJSON with longitude before latitude.")
	}
	if err != nil {
		return "", err
	}
	switch {
	case empty:
		return "", geometryErr("The polygon is empty.")
	case farM > cityRadiusM:
		return "", geometryErr("Some points are more than 50 km from the city centre. Check that longitude comes before latitude.").
			With("farthestKm", int(farM/1000))
	case !valid:
		return "", geometryErr("The polygon is not valid: " + reason + ".").With("reason", reason)
	case vertices > maxZoneVertices:
		return "", geometryErr(fmt.Sprintf("The polygon has %d points; the limit is %d.", vertices, maxZoneVertices))
	case areaM2 < minZoneAreaM2 || areaM2 > maxZoneAreaM2:
		return "", geometryErr(fmt.Sprintf("The zone is %.2f km²; it must be between 0.25 and 500 km².", areaM2/1e6)).
			With("areaKm2", float64(int(areaM2/1e4))/100)
	case !normValid:
		return "", geometryErr("The polygon has points too close together to store. Simplify it and try again.")
	}
	return norm, nil
}

// checkOverlap rejects a polygon that overlaps another ACTIVE zone of the city by more than the
// shared-edge tolerance (doc 16 §8.2 rule 5).
func checkOverlap(ctx context.Context, tx pgx.Tx, cityID, zoneID uuid.UUID, geom string) error {
	rows, err := tx.Query(ctx, `SELECT z.code FROM zones z
		WHERE z.city_id = $1 AND z.id <> $2 AND z.status = 'ACTIVE'
		  AND ST_Intersects(z.boundary, ST_SetSRID(ST_GeomFromGeoJSON($3), 4326))
		  AND ST_Area(ST_Intersection(z.boundary, ST_SetSRID(ST_GeomFromGeoJSON($3), 4326))::geography) > $4
		ORDER BY z.code`, cityID, zoneID, geom, overlapToleranceM)
	if err != nil {
		return err
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(codes) > 0 {
		return apperr.Conflict(apperr.CodeZoneOverlap, "This zone overlaps "+strings.Join(codes, ", ")+".").With("zones", codes)
	}
	return nil
}

// reassignOutlets recomputes every live or pending restaurant's zone after a zone change in tx
// (doc 16 §2: the active zone covering the outlet). An ACTIVE restaurant left outside every active
// zone blocks the change. When confirm is false, moving an ACTIVE restaurant to another zone also
// blocks it, so ops see who is affected before they save (doc 16 §8.3).
func reassignOutlets(ctx context.Context, tx pgx.Tx, cityID uuid.UUID, confirm bool) ([]OutletChange, error) {
	rows, err := tx.Query(ctx, `SELECT r.id, r.name, r.status, r.zone_id,
		(SELECT z.id FROM zones z WHERE z.city_id = r.city_id AND z.status = 'ACTIVE' AND ST_Covers(z.boundary, r.location::geometry)
		 ORDER BY z.priority DESC, ST_Area(z.boundary) ASC, z.id LIMIT 1)
		FROM restaurants r WHERE r.city_id = $1 AND r.status NOT IN ('REJECTED','OFFBOARDED') ORDER BY r.name, r.id`, cityID)
	if err != nil {
		return nil, err
	}
	var all []OutletChange
	for rows.Next() {
		var c OutletChange
		if err := rows.Scan(&c.RestaurantID, &c.Name, &c.Status, &c.FromZoneID, &c.ToZoneID); err != nil {
			rows.Close()
			return nil, err
		}
		if !sameZone(c.FromZoneID, c.ToZoneID) {
			all = append(all, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var outside, moved []OutletChange
	for _, c := range all {
		if c.Status != "ACTIVE" {
			continue
		}
		if c.ToZoneID == nil {
			outside = append(outside, c)
		} else {
			moved = append(moved, c)
		}
	}
	if len(outside) > 0 {
		return nil, apperr.Conflict(apperr.CodeConflict, fmt.Sprintf(
			"%d live restaurant(s) would be outside every active zone. Suspend them or change the shape first.", len(outside))).
			With("outletsOutside", outside)
	}
	if len(moved) > 0 && !confirm {
		return nil, apperr.Conflict(apperr.CodeConflict, fmt.Sprintf(
			"%d live restaurant(s) would move to another zone. Save again with confirmOutletImpact to go ahead.", len(moved))).
			With("outletChanges", moved)
	}
	for _, c := range all {
		if _, err := tx.Exec(ctx, `UPDATE restaurants SET zone_id = $2 WHERE id = $1`, c.RestaurantID, c.ToZoneID); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func sameZone(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func validZoneText(in ZoneInput, fields *[]apperr.FieldError) {
	checkText(fields, "name", in.Name, 2, 80)
	checkI18n(fields, "nameI18n", in.NameI18n)
	if in.Priority != nil && (*in.Priority < 0 || *in.Priority > 100) {
		*fields = append(*fields, field("priority", "OUT_OF_RANGE", "must be between 0 and 100"))
	}
}

// AdminCreateZone adds a DRAFT zone.
func (s *service) AdminCreateZone(ctx context.Context, p *auth.Principal, in ZoneInput) (AdminZone, error) {
	if err := geoAdmin(p); err != nil {
		return AdminZone{}, err
	}
	var fields []apperr.FieldError
	if in.CityID == nil {
		fields = append(fields, field("cityId", "REQUIRED", "is required"))
	}
	if !zoneCodeRe.MatchString(in.Code) {
		fields = append(fields, field("code", "PATTERN", "must be 2 to 20 capital letters, digits or dashes"))
	}
	validZoneText(in, &fields)
	if in.ConfirmOutletImpact {
		fields = append(fields, field("confirmOutletImpact", "NOT_ALLOWED", "only applies when editing a zone"))
	}
	if len(fields) > 0 {
		return AdminZone{}, apperr.Validation(fields...)
	}
	if !p.InCityScope(*in.CityID) {
		return AdminZone{}, apperr.NotFound("City not found.")
	}
	geom, err := s.checkGeometry(ctx, *in.CityID, in.Geometry)
	if err != nil {
		return AdminZone{}, err
	}
	priority := 0
	if in.Priority != nil {
		priority = *in.Priority
	}
	id := uuid.New()
	var out AdminZone
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO zones (id, city_id, code, name, name_i18n, boundary, priority, created_by)
			VALUES ($1,$2,$3,$4,$5, ST_SetSRID(ST_GeomFromGeoJSON($6),4326), $7, $8)`,
			id, *in.CityID, in.Code, strings.TrimSpace(in.Name), jsonOf(cleanI18n(in.NameI18n)), geom, priority, p.UserID)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "This city already has a zone with that code.")
		}
		if err != nil {
			return err
		}
		if out, err = s.loadZone(ctx, tx, p, id); err != nil {
			return err
		}
		return s.audit(ctx, tx, p, out.CityID, "zone.create", "zone", id, "",
			map[string]any{"code": out.Code, "name": out.Name, "geometry": out.Geometry})
	})
	return out, err
}

// AdminUpdateZone changes a zone's name, priority or polygon (If-Match). The geometry may be left
// out to keep the current one.
func (s *service) AdminUpdateZone(ctx context.Context, p *auth.Principal, id uuid.UUID, version int, in ZoneInput) (AdminZone, error) {
	if err := geoAdmin(p); err != nil {
		return AdminZone{}, err
	}
	var fields []apperr.FieldError
	if in.CityID != nil {
		fields = append(fields, field("cityId", "READ_ONLY", "a zone cannot move to another city"))
	}
	validZoneText(in, &fields)
	if len(fields) > 0 {
		return AdminZone{}, apperr.Validation(fields...)
	}
	current, err := s.loadZone(ctx, s.deps.Pool, p, id)
	if err != nil {
		return AdminZone{}, err
	}
	if in.Code != "" && in.Code != current.Code {
		return AdminZone{}, apperr.Validation(field("code", "READ_ONLY", "a zone's code cannot change"))
	}
	geom := string(current.Geometry)
	if len(bytes.TrimSpace(in.Geometry)) > 0 {
		if geom, err = s.checkGeometry(ctx, current.CityID, in.Geometry); err != nil {
			return AdminZone{}, err
		}
	}
	var out AdminZone
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM zones WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		before, err := s.loadZone(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if err := versionCheck(before.Version, version); err != nil {
			return err
		}
		priority := before.Priority
		if in.Priority != nil {
			priority = *in.Priority
		}
		if before.Status == "ACTIVE" {
			if err := checkOverlap(ctx, tx, before.CityID, id, geom); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET name = $2, name_i18n = $3, priority = $4,
			boundary = ST_SetSRID(ST_GeomFromGeoJSON($5),4326), version = version + 1 WHERE id = $1`,
			id, strings.TrimSpace(in.Name), jsonOf(cleanI18n(in.NameI18n)), priority, geom); err != nil {
			return err
		}
		var moved []OutletChange
		if before.Status == "ACTIVE" {
			if moved, err = reassignOutlets(ctx, tx, before.CityID, in.ConfirmOutletImpact); err != nil {
				return err
			}
		}
		if out, err = s.loadZone(ctx, tx, p, id); err != nil {
			return err
		}
		out.OutletChanges = moved
		changes := map[string]any{}
		if out.Name != before.Name {
			changes["name"] = change(before.Name, out.Name)
		}
		if !maps.Equal(out.NameI18n, before.NameI18n) {
			changes["nameI18n"] = change(before.NameI18n, out.NameI18n)
		}
		if out.Priority != before.Priority {
			changes["priority"] = change(before.Priority, out.Priority)
		}
		if !bytes.Equal(out.Geometry, before.Geometry) {
			changes["geometry"] = change(before.Geometry, out.Geometry)
		}
		if len(moved) > 0 {
			changes["outletChanges"] = moved
		}
		return s.audit(ctx, tx, p, out.CityID, "zone.update", "zone", id, "", changes)
	})
	return out, err
}

// zoneCommand runs one status or pause change on a locked zone, bumps its version and audits it.
func (s *service) zoneCommand(ctx context.Context, p *auth.Principal, id uuid.UUID, action, reason string,
	run func(tx pgx.Tx, z AdminZone) (map[string]any, []OutletChange, error)) (AdminZone, error) {
	if err := geoAdmin(p); err != nil {
		return AdminZone{}, err
	}
	var out AdminZone
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM zones WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		z, err := s.loadZone(ctx, tx, p, id)
		if err != nil {
			return err
		}
		changes, moved, err := run(tx, z)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		if out, err = s.loadZone(ctx, tx, p, id); err != nil {
			return err
		}
		out.OutletChanges = moved
		if len(moved) > 0 {
			changes["outletChanges"] = moved
		}
		return s.audit(ctx, tx, p, z.CityID, action, "zone", id, reason, changes)
	})
	return out, err
}

func statusConflict(z AdminZone, want string) error {
	return apperr.Conflict(apperr.CodeConflict, "This zone is "+strings.ToLower(z.Status)+"; "+want+".").
		With("currentStatus", z.Status)
}

// AdminActivateZone makes a DRAFT or INACTIVE zone ACTIVE. It needs an approved fee config and no
// overlap; restaurants it now covers are moved into it.
func (s *service) AdminActivateZone(ctx context.Context, p *auth.Principal, id uuid.UUID) (AdminZone, error) {
	return s.zoneCommand(ctx, p, id, "zone.activate", "", func(tx pgx.Tx, z AdminZone) (map[string]any, []OutletChange, error) {
		if z.Status == "ACTIVE" {
			return nil, nil, statusConflict(z, "it is already active")
		}
		if !z.HasFeeConfig {
			return nil, nil, apperr.Unprocessable(apperr.CodeValidationFailed,
				"No approved delivery fee config covers this zone yet.").With("missing", []string{"FEE_CONFIG"})
		}
		if err := checkOverlap(ctx, tx, z.CityID, z.ID, string(z.Geometry)); err != nil {
			return nil, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET status = 'ACTIVE' WHERE id = $1`, z.ID); err != nil {
			return nil, nil, err
		}
		moved, err := reassignOutlets(ctx, tx, z.CityID, true)
		return map[string]any{"status": change(z.Status, "ACTIVE")}, moved, err
	})
}

// AdminDeactivateZone takes an ACTIVE zone out of service. Live restaurants must still be covered
// by another active zone, and only a super admin may switch off a live city's last active zone.
func (s *service) AdminDeactivateZone(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (AdminZone, error) {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 3 || n > 500 {
		return AdminZone{}, apperr.Validation(field("reason", "LENGTH", "must be 3 to 500 characters"))
	}
	return s.zoneCommand(ctx, p, id, "zone.deactivate", reason, func(tx pgx.Tx, z AdminZone) (map[string]any, []OutletChange, error) {
		if z.Status != "ACTIVE" {
			return nil, nil, statusConflict(z, "only an active zone can be deactivated")
		}
		var others int
		var cityStatus string
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM zones WHERE city_id = $1 AND status = 'ACTIVE' AND id <> $2),
			(SELECT status FROM cities WHERE id = $1)`, z.CityID, z.ID).Scan(&others, &cityStatus); err != nil {
			return nil, nil, err
		}
		if others == 0 && cityStatus == "LIVE" {
			if err := superOnly(p, "switch off a live city's last active zone"); err != nil {
				return nil, nil, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET status = 'INACTIVE', paused_until = NULL, pause_reason = NULL,
			pause_message_i18n = '{}', paused_by = NULL WHERE id = $1`, z.ID); err != nil {
			return nil, nil, err
		}
		moved, err := reassignOutlets(ctx, tx, z.CityID, true)
		return map[string]any{"status": change(z.Status, "INACTIVE")}, moved, err
	})
}

// AdminPauseZone stops new orders into and out of an ACTIVE zone until pausedUntil (at most a
// week ahead) with a customer message (doc 16 §6.3). Pausing a paused zone changes the pause.
func (s *service) AdminPauseZone(ctx context.Context, p *auth.Principal, id uuid.UUID, in ZonePause) (AdminZone, error) {
	now := s.deps.Clock.Now()
	var fields []apperr.FieldError
	if !slices.Contains(pauseReasons, in.ReasonCode) {
		fields = append(fields, field("reasonCode", "ENUM", "must be one of "+strings.Join(pauseReasons, ", ")))
	}
	switch {
	case in.PausedUntil.IsZero():
		fields = append(fields, field("pausedUntil", "REQUIRED", "is required"))
	case !in.PausedUntil.After(now):
		fields = append(fields, field("pausedUntil", "IN_PAST", "must be in the future"))
	case in.PausedUntil.After(now.Add(maxPause)):
		fields = append(fields, field("pausedUntil", "TOO_LATE", "must be within 7 days"))
	}
	msg := cleanI18n(in.MessageI18n)
	checkI18n(&fields, "messageI18n", msg)
	if msg["en"] == "" {
		fields = append(fields, field("messageI18n.en", "REQUIRED", "customers need a message in English"))
	}
	if len(fields) > 0 {
		return AdminZone{}, apperr.Validation(fields...)
	}
	return s.zoneCommand(ctx, p, id, "zone.pause", in.ReasonCode, func(tx pgx.Tx, z AdminZone) (map[string]any, []OutletChange, error) {
		if z.Status != "ACTIVE" {
			return nil, nil, statusConflict(z, "only an active zone can be paused")
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET paused_until = $2, pause_reason = $3, pause_message_i18n = $4, paused_by = $5
			WHERE id = $1`, z.ID, in.PausedUntil.UTC(), in.ReasonCode, jsonOf(msg), p.UserID); err != nil {
			return nil, nil, err
		}
		var was *time.Time
		if z.Paused {
			was = z.PausedUntil
		}
		return map[string]any{"pausedUntil": change(was, in.PausedUntil.UTC()), "message": msg}, nil, nil
	})
}

// AdminResumeZone ends a pause early.
func (s *service) AdminResumeZone(ctx context.Context, p *auth.Principal, id uuid.UUID) (AdminZone, error) {
	return s.zoneCommand(ctx, p, id, "zone.resume", "", func(tx pgx.Tx, z AdminZone) (map[string]any, []OutletChange, error) {
		if !z.Paused {
			return nil, nil, apperr.Conflict(apperr.CodeConflict, "This zone is not paused.")
		}
		if _, err := tx.Exec(ctx, `UPDATE zones SET paused_until = NULL, pause_reason = NULL, pause_message_i18n = '{}',
			paused_by = NULL WHERE id = $1`, z.ID); err != nil {
			return nil, nil, err
		}
		return map[string]any{"pausedUntil": change(z.PausedUntil, nil)}, nil, nil
	})
}
