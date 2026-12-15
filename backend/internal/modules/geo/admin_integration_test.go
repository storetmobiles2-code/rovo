//go:build integration

package geo_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

// adminClient signs the seeded admin in with password and TOTP (which also counts as a step-up).
func adminClient(t *testing.T, env *apptest.Env, adm seed.Admin) *apptest.Client {
	t.Helper()
	c := env.Client(apptest.AdminHost)
	login := c.Do(http.MethodPost, "/api/v1/auth/admin/login", map[string]any{"email": adm.Email, "password": adm.Password})
	if login.Code != http.StatusOK {
		t.Fatalf("admin login = %d %s", login.Code, login.Body)
	}
	exec(t, env, `UPDATE admin_credentials SET totp_last_step = NULL`)
	code, err := auth.TOTPCode(adm.TOTPSecret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mfa := c.Do(http.MethodPost, "/api/v1/auth/admin/mfa", map[string]any{"mfaToken": login.JSON["mfaToken"], "totp": code})
	if mfa.Code != http.StatusOK {
		t.Fatalf("admin mfa = %d %s", mfa.Code, mfa.Body)
	}
	return c
}

func ifMatch(v any) http.Header { return http.Header{"If-Match": {fmt.Sprintf(`"v%v"`, v)}} }

func problemCode(res *apptest.Response) string { s, _ := res.JSON["code"].(string); return s }

func want(t *testing.T, what string, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Code != status || (code != "" && problemCode(res) != code) {
		t.Fatalf("%s = %d %s, want %d %s", what, res.Code, res.Body, status, code)
	}
}

func scalar(t *testing.T, env *apptest.Env, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := env.DB.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return s
}

func square(lng0, lat0, lng1, lat1 float64) map[string]any {
	return map[string]any{"type": "Polygon", "coordinates": [][][]float64{{
		{lng0, lat0}, {lng1, lat0}, {lng1, lat1}, {lng0, lat1}, {lng0, lat0}}}}
}

func TestAdminGeoAccess(t *testing.T) {
	env := apptest.New(t)
	s := env.Seed()
	// The customer host does not serve admin routes at all.
	cust := env.Client(apptest.CustomerHost)
	want(t, "customer host", cust.Do(http.MethodGet, "/api/v1/admin/zones?cityId="+s.CityID.String(), nil), http.StatusNotFound, "")
	// Signed out on the admin host.
	want(t, "signed out", env.Client(apptest.AdminHost).Do(http.MethodGet, "/api/v1/admin/cities", nil), http.StatusUnauthorized, "")

	// An ops admin manages zones but cannot add cities or change a city's status.
	exec(t, env, `UPDATE user_roles SET role = 'ADMIN_OPS' WHERE user_id = $1 AND role = 'ADMIN_SUPER'`, s.Admin.UserID)
	ops := adminClient(t, env, s.Admin)
	want(t, "ops list cities", ops.Do(http.MethodGet, "/api/v1/admin/cities", nil), http.StatusOK, "")
	want(t, "ops create city", ops.Do(http.MethodPost, "/api/v1/admin/cities", map[string]any{
		"code": "HYD", "slug": "hyderabad", "name": "Hyderabad", "stateName": "Telangana", "gstStateCode": "36",
		"centroid": map[string]any{"lat": 17.385, "lng": 78.4867}}), http.StatusForbidden, "FORBIDDEN")
	want(t, "ops city status", ops.DoWith(http.MethodPatch, "/api/v1/admin/cities/"+s.CityID.String(),
		map[string]any{"status": "PAUSED"}, ifMatch(1)), http.StatusForbidden, "FORBIDDEN")
	want(t, "ops rename city", ops.DoWith(http.MethodPatch, "/api/v1/admin/cities/"+s.CityID.String(),
		map[string]any{"name": "Mahabubnagar Town"}, ifMatch(1)), http.StatusOK, "")
}

func TestAdminCities(t *testing.T) {
	env := apptest.New(t)
	s := env.Seed()
	c := adminClient(t, env, s.Admin)
	city := "/api/v1/admin/cities/" + s.CityID.String()

	res := c.Do(http.MethodGet, "/api/v1/admin/cities", nil)
	want(t, "list", res, http.StatusOK, "")
	items, _ := res.JSON["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("cities = %v", res.JSON)
	}
	mbnr := items[0].(map[string]any)
	if mbnr["code"] != "MBNR" || mbnr["activeZones"] != float64(1) || mbnr["hasFeeConfig"] != true ||
		mbnr["localities"] != float64(12) || mbnr["version"] != float64(1) {
		t.Errorf("city = %v", mbnr)
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", res.Header().Get("Cache-Control"))
	}

	want(t, "no If-Match", c.Do(http.MethodPatch, city, map[string]any{"name": "X City"}), http.StatusPreconditionRequired, "")
	want(t, "stale", c.DoWith(http.MethodPatch, city, map[string]any{"name": "X City"}, ifMatch(9)), http.StatusPreconditionFailed, "")
	want(t, "empty", c.DoWith(http.MethodPatch, city, map[string]any{}, ifMatch(1)), http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "bad status", c.DoWith(http.MethodPatch, city, map[string]any{"status": "OPEN"}, ifMatch(1)), http.StatusBadRequest, "VALIDATION_FAILED")
	res = c.DoWith(http.MethodPatch, city, map[string]any{"status": "PAUSED"}, ifMatch(1))
	want(t, "pause city", res, http.StatusOK, "")
	if res.JSON["status"] != "PAUSED" || res.Header().Get("ETag") != `"v2"` {
		t.Errorf("paused = %v %s", res.JSON, res.Header().Get("ETag"))
	}
	pub := env.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/public/serviceability?"+centre, nil)
	if pub.JSON["status"] != "CITY_NOT_LIVE" {
		t.Errorf("paused city serviceability = %v", pub.JSON)
	}
	want(t, "live again", c.DoWith(http.MethodPatch, city, map[string]any{"status": "LIVE"}, ifMatch(2)), http.StatusOK, "")

	newCity := map[string]any{"code": "HYD", "slug": "hyderabad", "name": "Hyderabad", "stateName": "Telangana",
		"gstStateCode": "36", "centroid": map[string]any{"lat": 17.385, "lng": 78.4867}}
	res = c.Do(http.MethodPost, "/api/v1/admin/cities", newCity)
	want(t, "create city", res, http.StatusCreated, "")
	if res.JSON["status"] != "PLANNED" || res.JSON["timezone"] != "Asia/Kolkata" {
		t.Errorf("new city = %v", res.JSON)
	}
	hyd := "/api/v1/admin/cities/" + res.JSON["id"].(string)
	want(t, "duplicate city", c.Do(http.MethodPost, "/api/v1/admin/cities", newCity), http.StatusConflict, "DUPLICATE")
	bad := map[string]any{"code": "hy", "slug": "H", "name": "H", "stateName": "", "gstStateCode": "3",
		"timezone": "Mars/Base", "centroid": map[string]any{"lat": 0, "lng": 0}}
	if res := c.Do(http.MethodPost, "/api/v1/admin/cities", bad); res.Code != http.StatusBadRequest ||
		strings.Count(res.Body.String(), `"field"`) < 6 {
		t.Errorf("bad city = %d %s", res.Code, res.Body)
	}
	res = c.DoWith(http.MethodPatch, hyd, map[string]any{"status": "LIVE"}, ifMatch(1))
	want(t, "unready city live", res, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	if !strings.Contains(res.Body.String(), "ACTIVE_ZONE") || !strings.Contains(res.Body.String(), "FEE_CONFIG") {
		t.Errorf("missing list = %s", res.Body)
	}
	if n := scalar(t, env, `SELECT count(*)::text FROM audit_logs WHERE resource_type = 'city'`); n != "3" {
		t.Errorf("city audit rows = %s, want 3", n)
	}
}

func TestAdminLocalities(t *testing.T) {
	env := apptest.New(t)
	s := env.Seed()
	c := adminClient(t, env, s.Admin)
	cid := s.CityID.String()

	res := c.Do(http.MethodGet, "/api/v1/admin/localities?cityId="+cid, nil)
	want(t, "list", res, http.StatusOK, "")
	if items, _ := res.JSON["items"].([]any); len(items) != 12 || res.JSON["nextCursor"] != nil {
		t.Fatalf("localities = %v", res.JSON)
	}
	want(t, "no city", c.Do(http.MethodGet, "/api/v1/admin/localities", nil), http.StatusBadRequest, "VALIDATION_FAILED")

	body := map[string]any{"cityId": cid, "name": "Test Nagar", "nameI18n": map[string]any{"te": "టెస్ట్ నగర్"},
		"slug": "test-nagar", "pinCodes": []string{"509001", "509001"}, "searchAliases": []string{"tn"},
		"centroid": map[string]any{"lat": 16.745, "lng": 78.01}}
	res = c.Do(http.MethodPost, "/api/v1/admin/localities", body)
	want(t, "create", res, http.StatusCreated, "")
	if pins, _ := res.JSON["pinCodes"].([]any); len(pins) != 1 || res.JSON["isActive"] != true {
		t.Errorf("created = %v", res.JSON)
	}
	loc := "/api/v1/admin/localities/" + res.JSON["id"].(string)
	want(t, "duplicate slug", c.Do(http.MethodPost, "/api/v1/admin/localities", body), http.StatusConflict, "DUPLICATE")
	body["slug"], body["centroid"] = "far-away", map[string]any{"lat": 17.385, "lng": 78.4867}
	want(t, "far centroid", c.Do(http.MethodPost, "/api/v1/admin/localities", body), http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "missing fields", c.Do(http.MethodPost, "/api/v1/admin/localities", map[string]any{"name": "X"}), http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "bad pin", c.Do(http.MethodPost, "/api/v1/admin/localities", map[string]any{"cityId": cid, "name": "Pin Test",
		"slug": "pin-test", "pinCodes": []string{"12345"}, "centroid": map[string]any{"lat": 16.745, "lng": 78.01}}),
		http.StatusBadRequest, "VALIDATION_FAILED")

	pub := func(q string) int {
		res := env.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/public/localities?cityId="+cid+"&q="+q, nil)
		return strings.Count(res.Body.String(), `"id"`)
	}
	if pub("test") != 1 {
		t.Errorf("public search for the new locality found %d", pub("test"))
	}

	want(t, "patch no If-Match", c.Do(http.MethodPatch, loc, map[string]any{"isActive": false}), http.StatusPreconditionRequired, "")
	want(t, "patch city", c.DoWith(http.MethodPatch, loc, map[string]any{"cityId": cid}, ifMatch(1)), http.StatusBadRequest, "VALIDATION_FAILED")
	res = c.DoWith(http.MethodPatch, loc, map[string]any{"isActive": false, "name": "Test Nagar East"}, ifMatch(1))
	want(t, "patch", res, http.StatusOK, "")
	if res.JSON["isActive"] != false || res.JSON["name"] != "Test Nagar East" || res.JSON["version"] != float64(2) ||
		res.JSON["slug"] != "test-nagar" {
		t.Errorf("patched = %v", res.JSON)
	}
	if pub("test") != 0 {
		t.Errorf("inactive locality still listed publicly")
	}
	want(t, "stale patch", c.DoWith(http.MethodPatch, loc, map[string]any{"isActive": true}, ifMatch(1)), http.StatusPreconditionFailed, "")
	if n := scalar(t, env, `SELECT count(*)::text FROM audit_logs WHERE resource_type = 'locality'`); n != "2" {
		t.Errorf("locality audit rows = %s, want 2", n)
	}
}

func TestAdminZones(t *testing.T) {
	env := apptest.New(t)
	s := env.Seed()
	c := adminClient(t, env, s.Admin)
	cid := s.CityID.String()
	core := "/api/v1/admin/zones/" + s.ZoneID.String()
	create := func(code string, geom any) *apptest.Response {
		return c.Do(http.MethodPost, "/api/v1/admin/zones", map[string]any{"cityId": cid, "code": code, "name": "Zone " + code, "geometry": geom})
	}

	res := c.Do(http.MethodGet, "/api/v1/admin/zones?cityId="+cid, nil)
	want(t, "list", res, http.StatusOK, "")
	items, _ := res.JSON["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("zones = %v", res.JSON)
	}
	z := items[0].(map[string]any)
	if z["code"] != "MBNR-CORE" || z["status"] != "ACTIVE" || z["activeOutlets"] != float64(4) || z["hasFeeConfig"] != true {
		t.Errorf("core = %v", z)
	}
	if geom, _ := z["geometry"].(map[string]any); geom["type"] != "MultiPolygon" {
		t.Errorf("geometry = %v", z["geometry"])
	}

	// Geometry checks (doc 16 §8.2).
	north := square(78.00, 16.80, 78.03, 16.83)
	flipped := square(16.80, 78.00, 16.83, 78.03)
	bowtie := map[string]any{"type": "Polygon", "coordinates": [][][]float64{{
		{78.00, 16.80}, {78.03, 16.83}, {78.03, 16.80}, {78.00, 16.83}, {78.00, 16.80}}}}
	tiny := square(78.00, 16.80, 78.001, 16.801)
	for name, geom := range map[string]any{
		"flipped": flipped, "bowtie": bowtie, "tiny": tiny, "point": map[string]any{"type": "Point", "coordinates": []float64{78, 16.8}},
		"junk": map[string]any{"type": "Polygon", "coordinates": "x"},
		"two":  map[string]any{"type": "FeatureCollection", "features": []any{map[string]any{"type": "Feature", "geometry": north}, map[string]any{"type": "Feature", "geometry": north}}},
	} {
		want(t, name, create("BAD-"+strings.ToUpper(name), geom), http.StatusUnprocessableEntity, "ZONE_GEOMETRY_INVALID")
	}
	want(t, "no geometry", create("NOGEOM", nil), http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "bad code", create("north", north), http.StatusBadRequest, "VALIDATION_FAILED")

	// A Feature wrapping the polygon is accepted, as geojson.io exports it.
	res = create("MBNR-NORTH", map[string]any{"type": "Feature", "properties": map[string]any{}, "geometry": north})
	want(t, "create", res, http.StatusCreated, "")
	if res.JSON["status"] != "DRAFT" || res.JSON["version"] != float64(1) {
		t.Errorf("created = %v", res.JSON)
	}
	if a, _ := res.JSON["areaKm2"].(float64); a < 9 || a > 12 {
		t.Errorf("areaKm2 = %v", res.JSON["areaKm2"])
	}
	northID := res.JSON["id"].(string)
	nz := "/api/v1/admin/zones/" + northID
	want(t, "duplicate code", create("MBNR-NORTH", north), http.StatusConflict, "DUPLICATE")
	// A draft does not change serviceability.
	inNorth := "lat=16.815&lng=78.015"
	pub := func(q string) any {
		return env.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/public/serviceability?"+q, nil).JSON["status"]
	}
	if st := pub(inNorth); st != "OUTSIDE_SERVICE_AREA" {
		t.Errorf("draft zone serviceability = %v", st)
	}

	res = c.Do(http.MethodPost, nz+"/activate", nil)
	want(t, "activate", res, http.StatusOK, "")
	if res.JSON["status"] != "ACTIVE" || res.JSON["version"] != float64(2) {
		t.Errorf("activated = %v", res.JSON)
	}
	want(t, "activate twice", c.Do(http.MethodPost, nz+"/activate", nil), http.StatusConflict, "CONFLICT")
	if st := pub(inNorth); st != "SERVICEABLE" {
		t.Errorf("active zone serviceability = %v", st)
	}

	// An overlapping zone can be drafted but not activated, and an active zone cannot grow into another.
	res = create("MBNR-OVER", square(78.02, 16.74, 78.06, 16.78))
	want(t, "overlap draft", res, http.StatusCreated, "")
	want(t, "overlap activate", c.Do(http.MethodPost, "/api/v1/admin/zones/"+res.JSON["id"].(string)+"/activate", nil),
		http.StatusConflict, "ZONE_OVERLAP")
	want(t, "grow into core", c.DoWith(http.MethodPut, nz, map[string]any{"name": "Zone north",
		"geometry": square(78.00, 16.78, 78.03, 16.83)}, ifMatch(2)), http.StatusConflict, "ZONE_OVERLAP")
	// Sharing an edge is fine: the north square already touches nothing; a rename keeps the shape.
	res = c.DoWith(http.MethodPut, nz, map[string]any{"name": "Zone north", "priority": 5}, ifMatch(2))
	want(t, "rename", res, http.StatusOK, "")
	if res.JSON["name"] != "Zone north" || res.JSON["priority"] != float64(5) || res.JSON["version"] != float64(3) {
		t.Errorf("renamed = %v", res.JSON)
	}
	want(t, "code change", c.DoWith(http.MethodPut, nz, map[string]any{"code": "OTHER", "name": "Zone north"}, ifMatch(3)),
		http.StatusBadRequest, "VALIDATION_FAILED")

	// Shrinking the core would leave live restaurants outside every zone: blocked even when confirmed.
	res = c.DoWith(http.MethodPut, core, map[string]any{"name": "Core", "geometry": square(77.99, 16.735, 78.02, 16.765),
		"confirmOutletImpact": true}, ifMatch(1))
	want(t, "shrink core", res, http.StatusConflict, "CONFLICT")
	if !strings.Contains(res.Body.String(), "outletsOutside") || !strings.Contains(res.Body.String(), "Demo Tiffin Centre") {
		t.Errorf("shrink details = %s", res.Body)
	}

	// A live restaurant whose zone would change needs confirmOutletImpact.
	exec(t, env, `UPDATE restaurants SET zone_id = $1 WHERE slug = 'demo-chinese-corner'`, northID)
	res = c.DoWith(http.MethodPut, core, map[string]any{"name": "Mahabubnagar core"}, ifMatch(1))
	want(t, "unconfirmed move", res, http.StatusConflict, "CONFLICT")
	if !strings.Contains(res.Body.String(), "outletChanges") {
		t.Errorf("move details = %s", res.Body)
	}
	res = c.DoWith(http.MethodPut, core, map[string]any{"name": "Mahabubnagar core", "confirmOutletImpact": true}, ifMatch(1))
	want(t, "confirmed move", res, http.StatusOK, "")
	if moved, _ := res.JSON["outletChanges"].([]any); len(moved) != 1 {
		t.Errorf("outletChanges = %v", res.JSON["outletChanges"])
	}
	if zid := scalar(t, env, `SELECT zone_id::text FROM restaurants WHERE slug = 'demo-chinese-corner'`); zid != s.ZoneID.String() {
		t.Errorf("chinese corner zone = %s", zid)
	}

	// Pause and resume (doc 16 §6.3).
	until := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	want(t, "pause past", c.Do(http.MethodPost, nz+"/pause", map[string]any{"reasonCode": "RAIN",
		"pausedUntil": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), "messageI18n": map[string]any{"en": "Rain."}}),
		http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "pause no message", c.Do(http.MethodPost, nz+"/pause", map[string]any{"reasonCode": "RAIN", "pausedUntil": until}),
		http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "pause bad reason", c.Do(http.MethodPost, nz+"/pause", map[string]any{"reasonCode": "LUNCH", "pausedUntil": until,
		"messageI18n": map[string]any{"en": "Rain."}}), http.StatusBadRequest, "VALIDATION_FAILED")
	res = c.Do(http.MethodPost, nz+"/pause", map[string]any{"reasonCode": "RAIN", "pausedUntil": until,
		"messageI18n": map[string]any{"en": "Paused for heavy rain.", "te": "వర్షం"}})
	want(t, "pause", res, http.StatusOK, "")
	if res.JSON["paused"] != true || res.JSON["pauseReason"] != "RAIN" {
		t.Errorf("paused = %v", res.JSON)
	}
	if st := pub(inNorth); st != "ZONE_PAUSED" {
		t.Errorf("paused zone serviceability = %v", st)
	}
	want(t, "resume", c.Do(http.MethodPost, nz+"/resume", nil), http.StatusOK, "")
	want(t, "resume twice", c.Do(http.MethodPost, nz+"/resume", nil), http.StatusConflict, "CONFLICT")
	if st := pub(inNorth); st != "SERVICEABLE" {
		t.Errorf("resumed zone serviceability = %v", st)
	}

	// Deactivate: a reason is required; the core cannot go while live outlets depend on it.
	want(t, "deactivate no reason", c.Do(http.MethodPost, nz+"/deactivate", map[string]any{"reason": ""}), http.StatusBadRequest, "VALIDATION_FAILED")
	want(t, "deactivate core", c.Do(http.MethodPost, core+"/deactivate", map[string]any{"reason": "Testing"}), http.StatusConflict, "CONFLICT")
	res = c.Do(http.MethodPost, nz+"/deactivate", map[string]any{"reason": "Not enough riders yet"})
	want(t, "deactivate", res, http.StatusOK, "")
	if res.JSON["status"] != "INACTIVE" {
		t.Errorf("deactivated = %v", res.JSON)
	}
	want(t, "pause inactive", c.Do(http.MethodPost, nz+"/pause", map[string]any{"reasonCode": "RAIN", "pausedUntil": until,
		"messageI18n": map[string]any{"en": "Rain."}}), http.StatusConflict, "CONFLICT")
	if st := pub(inNorth); st != "OUTSIDE_SERVICE_AREA" {
		t.Errorf("inactive zone serviceability = %v", st)
	}

	// Activation needs an approved fee config.
	exec(t, env, `UPDATE fee_configs SET status = 'RETIRED'`)
	want(t, "activate without fees", c.Do(http.MethodPost, nz+"/activate", nil), http.StatusUnprocessableEntity, "VALIDATION_FAILED")

	if n := scalar(t, env, `SELECT count(*)::text FROM audit_logs WHERE resource_type = 'zone'`); n != "8" {
		t.Errorf("zone audit rows = %s, want 8", n)
	}
	if n := scalar(t, env, `SELECT count(*)::text FROM audit_logs WHERE action = 'zone.update' AND changes ? 'outletChanges'`); n != "1" {
		t.Errorf("audited outlet moves = %s, want 1", n)
	}
}
