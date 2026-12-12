//go:build integration

package catalog_test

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

const (
	applicantPhone = "+919888800001"
	outsiderPhone  = "+919888800002"
	staffPhone     = "+919888800003"
	biryaniOwner   = "+919999900011" // seeded owner of Demo Biryani House (MIXED)
	tiffinOwner    = "+919999900012" // seeded owner of Demo Tiffin Centre (PURE_VEG)
)

type partnerEnv struct {
	*apptest.Env
	t    *testing.T
	seed *seed.Result
}

func newPartnerEnv(t *testing.T) *partnerEnv {
	e := &partnerEnv{Env: apptest.New(t), t: t}
	e.seed = e.Seed()
	return e
}

func (e *partnerEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.DB.Pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("exec %q: %v", sql, err)
	}
}

func (e *partnerEnv) scalar(sql string, args ...any) string {
	e.t.Helper()
	var s string
	if err := e.DB.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		e.t.Fatalf("query %q: %v", sql, err)
	}
	return s
}

func (e *partnerEnv) partner(phone string) *apptest.Client {
	e.t.Helper()
	c := e.Client(apptest.RestaurantHost)
	c.Login(phone)
	return c
}

// admin signs the seeded super admin in with password and TOTP (which also counts as a step-up).
func (e *partnerEnv) admin() *apptest.Client {
	e.t.Helper()
	adm := e.seed.Admin
	c := e.Client(apptest.AdminHost)
	login := c.Do(http.MethodPost, "/api/v1/auth/admin/login", map[string]any{"email": adm.Email, "password": adm.Password})
	if login.Code != http.StatusOK {
		e.t.Fatalf("admin login = %d %s", login.Code, login.Body)
	}
	e.resetTOTP()
	mfa := c.Do(http.MethodPost, "/api/v1/auth/admin/mfa", map[string]any{"mfaToken": login.JSON["mfaToken"], "totp": e.totp()})
	if mfa.Code != http.StatusOK {
		e.t.Fatalf("admin mfa = %d %s", mfa.Code, mfa.Body)
	}
	return c
}

func (e *partnerEnv) totp() string {
	e.t.Helper()
	code, err := auth.TOTPCode(e.seed.Admin.TOTPSecret, time.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	return code
}

// resetTOTP lets the test reuse a code from the current TOTP window.
func (e *partnerEnv) resetTOTP() { e.exec(`UPDATE admin_credentials SET totp_last_step = NULL`) }

func ifMatch(v any) http.Header { return http.Header{"If-Match": {fmt.Sprintf(`"v%v"`, v)}} }

func etag(t *testing.T, res *apptest.Response) http.Header {
	t.Helper()
	tag := res.Header().Get("ETag")
	if tag == "" {
		t.Fatalf("no ETag on %d %s", res.Code, res.Body)
	}
	return http.Header{"If-Match": {tag}}
}

func want(t *testing.T, res *apptest.Response, status int, contains ...string) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status = %d, want %d: %s", res.Code, status, res.Body)
	}
	for _, s := range contains {
		if !strings.Contains(res.Body.String(), s) {
			t.Fatalf("body lacks %q: %s", s, res.Body)
		}
	}
}

func inr(paise int) map[string]any { return map[string]any{"amountPaise": paise, "currency": "INR"} }

func application(fssai bool) map[string]any {
	body := map[string]any{
		"name": "Paradise Kitchen", "phone": "+919888811111", "address": "12-3, Station Road, New Town",
		"landmark": "Opposite the bus stand", "location": map[string]any{"lat": 16.7488, "lng": 78.0035},
		"pinCode": "509001", "cuisineCodes": []string{"BIRYANI", "NORTH_INDIAN"}, "dietType": "MIXED",
	}
	if fssai {
		body["fssaiLicenseNo"] = "12345678901234"
		body["fssaiValidUntil"] = time.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	}
	return body
}

func (e *partnerEnv) agreementCode(c *apptest.Client, rid string) (string, string) {
	e.t.Helper()
	res := c.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/agreement-otp", nil)
	want(e.t, res, http.StatusAccepted, `"agreementVersion":"2026-01"`)
	return res.JSON["challengeId"].(string), e.OTP(applicantPhone)
}

func submit(c *apptest.Client, rid, challenge, code string) *apptest.Response {
	return c.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/submit",
		map[string]any{"agreementVersion": "2026-01", "otpChallengeId": challenge, "otpCode": code})
}

func TestRestaurantOnboardingToLive(t *testing.T) {
	e := newPartnerEnv(t)
	p := e.partner(applicantPhone)
	base := "/api/v1/partner/restaurant-applications/"

	created := p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", application(false))
	want(t, created, http.StatusCreated, `"status":"DRAFT"`, `"outsideServiceArea":false`, `"myRole":"RESTAURANT_OWNER"`)
	rid := created.JSON["restaurantId"].(string)
	restaurant := created.JSON["restaurant"].(map[string]any)
	if restaurant["zoneId"] == nil {
		t.Fatalf("in-zone application has no zone: %v", restaurant)
	}

	list := p.Do(http.MethodGet, "/api/v1/partner/restaurants", nil)
	want(t, list, http.StatusOK, rid)

	// Missing FSSAI details are reported before the code is checked, so the code stays usable.
	challenge, code := e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusUnprocessableEntity, "KYC_INCOMPLETE", "FSSAI_LICENSE_NO", "FSSAI_VALID_UNTIL", "DOC_PAN_CARD")

	patch := map[string]any{"fssaiLicenseNo": "12345678901234", "fssaiValidUntil": time.Now().AddDate(1, 0, 0).Format(time.DateOnly)}
	want(t, p.Do(http.MethodPatch, base+rid, patch), http.StatusPreconditionRequired, "IF_MATCH_REQUIRED")
	want(t, p.DoWith(http.MethodPatch, base+rid, patch, ifMatch(99)), http.StatusPreconditionFailed)
	updated := p.DoWith(http.MethodPatch, base+rid, patch, etag(t, created))
	want(t, updated, http.StatusOK, `"fssaiLicenseNo":"12345678901234"`)

	e.fileKYC(p, rid)
	want(t, submit(p, rid, challenge, "000000"), http.StatusUnprocessableEntity, "OTP_INVALID")
	want(t, submit(p, rid, challenge, code), http.StatusOK, `"status":"SUBMITTED"`)
	want(t, p.DoWith(http.MethodPatch, base+rid, map[string]any{"name": "Paradise"}, etag(t, updated)), http.StatusConflict)
	// Not approved yet: the operating routes do not see it.
	want(t, p.Do(http.MethodGet, "/api/v1/partner/restaurants/"+rid+"/menu", nil), http.StatusNotFound)

	a := e.admin()
	queue := a.Do(http.MethodGet, "/api/v1/admin/restaurant-applications", nil)
	want(t, queue, http.StatusOK, rid, `"agreementVersion":"2026-01"`)

	e.approveKYC(a, rid)

	// A stale step-up is refused, and a fresh one lets the approval through.
	e.exec(`UPDATE sessions SET step_up_at = NULL WHERE user_id = $1`, e.seed.Admin.UserID)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil), http.StatusUnauthorized, "STEP_UP_REQUIRED")
	e.resetTOTP()
	want(t, a.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": e.totp()}), http.StatusOK)
	approved := a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil)
	want(t, approved, http.StatusOK, `"status":"ACTIVE"`, `"acceptingOrders":false`)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil), http.StatusConflict)
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE resource_id = $1 AND action = 'restaurant.approve'`, rid); n != "1" {
		t.Fatalf("approve audit entries = %s, want 1", n)
	}

	// The owner opens only once the go-live checklist is done.
	outlet := "/api/v1/partner/restaurants/" + rid
	want(t, p.Do(http.MethodPost, outlet+"/open", nil), http.StatusUnprocessableEntity, "OPERATING_HOURS", "MENU_MIN_ITEMS")

	got := p.Do(http.MethodGet, outlet, nil)
	want(t, got, http.StatusOK, `"status":"ACTIVE"`)
	week := []map[string]any{}
	for d := 1; d <= 7; d++ {
		week = append(week, map[string]any{"dayOfWeek": d, "slots": []map[string]any{
			{"opensAt": "00:00", "closesAt": "12:00"}, {"opensAt": "12:00", "closesAt": "00:00"}}})
	}
	want(t, p.DoWith(http.MethodPut, outlet+"/operating-hours", map[string]any{"week": week}, etag(t, got)), http.StatusOK, `"dayOfWeek":7`)

	cat := p.Do(http.MethodPost, outlet+"/menu-categories", map[string]any{"name": "Biryani"})
	want(t, cat, http.StatusCreated)
	catID := cat.JSON["id"]
	want(t, p.Do(http.MethodPost, outlet+"/menu-categories", map[string]any{"name": "Biryani"}), http.StatusConflict, "DUPLICATE")
	var firstItem *apptest.Response
	for i, veg := range []string{"NON_VEG", "NON_VEG", "VEG", "EGG", "VEG"} {
		res := p.Do(http.MethodPost, outlet+"/menu-items", map[string]any{
			"categoryId": catID, "name": fmt.Sprintf("Biryani %d", i+1), "vegType": veg, "price": inr(18000 + i*1000)})
		want(t, res, http.StatusCreated, `"version":1`)
		if firstItem == nil {
			firstItem = res
		}
	}
	want(t, p.Do(http.MethodPost, outlet+"/menu-items", map[string]any{
		"categoryId": catID, "name": "Chilled Beer", "vegType": "VEG", "price": inr(20000)}), http.StatusBadRequest, "RESTRICTED_TERM")

	item := outlet + "/menu-items/" + firstItem.JSON["id"].(string)
	edited := p.DoWith(http.MethodPatch, item, map[string]any{"price": inr(19900)}, etag(t, firstItem))
	want(t, edited, http.StatusOK, `"amountPaise":19900`, `"version":2`)
	want(t, p.DoWith(http.MethodPatch, item, map[string]any{"price": inr(20900)}, etag(t, firstItem)), http.StatusPreconditionFailed)

	opened := p.Do(http.MethodPost, outlet+"/open", nil)
	want(t, opened, http.StatusOK, `"acceptingOrders":true`)

	// Customers see the new outlet's menu.
	menu := e.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/public/restaurants/"+rid+"/menu", nil)
	want(t, menu, http.StatusOK, "Biryani 5")

	paused := p.Do(http.MethodPost, outlet+"/pause", map[string]any{"durationMinutes": 30, "reasonCode": "TOO_MANY_ORDERS"})
	want(t, paused, http.StatusOK)
	if paused.JSON["pausedUntil"] == nil {
		t.Fatalf("pause returned no end time: %s", paused.Body)
	}
	want(t, p.Do(http.MethodPost, outlet+"/pause", map[string]any{"durationMinutes": 45, "reasonCode": "TOO_MANY_ORDERS"}), http.StatusBadRequest)
	want(t, p.Do(http.MethodPost, outlet+"/resume", nil), http.StatusOK, `"pausedUntil":null`)
	want(t, p.Do(http.MethodPost, outlet+"/close", nil), http.StatusOK, `"acceptingOrders":false`)

	// Suspension stops the owner from opening until ops reinstates the outlet.
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/suspend", map[string]any{"reasonCode": "FOOD_SAFETY"}), http.StatusOK, `"status":"SUSPENDED"`)
	want(t, p.Do(http.MethodPost, outlet+"/open", nil), http.StatusForbidden)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/reinstate", map[string]any{"reason": "Kitchen inspected"}), http.StatusOK, `"status":"ACTIVE"`)
	want(t, p.Do(http.MethodPost, outlet+"/open", nil), http.StatusOK, `"acceptingOrders":true`)
}

func TestAdminSendsApplicationBack(t *testing.T) {
	e := newPartnerEnv(t)
	p := e.partner(applicantPhone)
	created := p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", application(true))
	want(t, created, http.StatusCreated)
	rid := created.JSON["restaurantId"].(string)
	e.fileKYC(p, rid)
	challenge, code := e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusOK)

	a := e.admin()
	admin := "/api/v1/admin/restaurants/" + rid
	want(t, a.Do(http.MethodPost, admin+"/request-changes", map[string]any{"reason": "Add a clearer landmark"}),
		http.StatusOK, `"status":"CHANGES_REQUESTED"`)

	got := p.Do(http.MethodGet, "/api/v1/partner/restaurants/"+rid, nil)
	want(t, got, http.StatusOK, `"reviewNote":"Add a clearer landmark"`)
	want(t, p.DoWith(http.MethodPatch, "/api/v1/partner/restaurant-applications/"+rid,
		map[string]any{"landmark": "Next to the SBI branch"}, etag(t, got)), http.StatusOK)

	// The used code cannot sign again; a new one is needed.
	want(t, submit(p, rid, challenge, code), http.StatusUnprocessableEntity, "OTP_EXPIRED")
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '1 minute'`)
	challenge, code = e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusOK, `"status":"SUBMITTED"`)

	want(t, a.Do(http.MethodPost, admin+"/reject", map[string]any{"reasonCode": "OTHER"}), http.StatusBadRequest)
	want(t, a.Do(http.MethodPost, admin+"/reject", map[string]any{"reasonCode": "OTHER", "note": "Duplicate outlet"}),
		http.StatusOK, `"status":"REJECTED"`)
	if n := e.scalar(`SELECT count(*)::text FROM user_roles WHERE restaurant_id = $1`, rid); n != "0" {
		t.Fatalf("rejected application granted %s roles", n)
	}
}

func TestPartnerAccessRules(t *testing.T) {
	e := newPartnerEnv(t)
	biryaniID := e.scalar(`SELECT id::text FROM restaurants WHERE name = 'Demo Biryani House'`)
	tiffinID := e.scalar(`SELECT id::text FROM restaurants WHERE name = 'Demo Tiffin Centre'`)
	outlet := "/api/v1/partner/restaurants/" + biryaniID

	owner := e.partner(biryaniOwner)
	got := owner.Do(http.MethodGet, outlet, nil)
	want(t, got, http.StatusOK, `"myRole":"RESTAURANT_OWNER"`)
	menu := owner.Do(http.MethodGet, outlet+"/menu", nil)
	want(t, menu, http.StatusOK, `"version":`)
	categories := menu.JSON["categories"].([]any)
	catID := categories[0].(map[string]any)["id"]
	itemID := categories[0].(map[string]any)["items"].([]any)[0].(map[string]any)["id"].(string)

	// Outsiders and other hosts never see the outlet.
	outsider := e.partner(outsiderPhone)
	want(t, outsider.Do(http.MethodGet, outlet, nil), http.StatusNotFound)
	want(t, outsider.Do(http.MethodPost, outlet+"/open", nil), http.StatusNotFound)
	want(t, e.Client(apptest.RestaurantHost).Do(http.MethodGet, "/api/v1/partner/restaurants", nil), http.StatusUnauthorized)
	customer := e.Client(apptest.CustomerHost)
	customer.Login("+919888800004")
	want(t, customer.Do(http.MethodGet, outlet, nil), http.StatusNotFound)
	want(t, customer.Do(http.MethodGet, "/api/v1/admin/restaurants", nil), http.StatusNotFound)

	// Staff without menu rights can mark items out of stock but cannot edit the menu or hours.
	staff := e.Client(apptest.RestaurantHost)
	staff.Login(staffPhone)
	staffID := e.scalar(`SELECT id::text FROM users WHERE phone_e164 = $1`, staffPhone)
	roleID := e.scalar(`INSERT INTO user_roles (id, user_id, role, restaurant_id) VALUES (gen_random_uuid(), $1, 'RESTAURANT_STAFF', $2) RETURNING id::text`, staffID, biryaniID)
	e.exec(`INSERT INTO restaurant_users (id, restaurant_id, user_id, role, user_role_id) VALUES (gen_random_uuid(), $1, $2, 'RESTAURANT_STAFF', $3)`, biryaniID, staffID, roleID)
	newItem := map[string]any{"categoryId": catID, "name": "Mutton Haleem", "vegType": "NON_VEG", "price": inr(22000)}
	want(t, staff.Do(http.MethodPost, outlet+"/menu-items", newItem), http.StatusForbidden)
	want(t, staff.DoWith(http.MethodPut, outlet+"/operating-hours", map[string]any{"week": []any{}}, etag(t, got)), http.StatusForbidden)
	until := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	want(t, staff.Do(http.MethodPost, outlet+"/menu-items/"+itemID+"/availability", map[string]any{"isAvailable": false, "until": until}),
		http.StatusOK, `"isAvailable":false`)
	want(t, staff.Do(http.MethodPost, outlet+"/menu-items/"+itemID+"/availability",
		map[string]any{"isAvailable": false, "until": time.Now().AddDate(0, 0, 8).UTC().Format(time.RFC3339)}), http.StatusBadRequest)
	e.exec(`UPDATE restaurant_users SET permissions = '{MENU_EDIT}' WHERE user_id = $1`, staffID)
	want(t, staff.Do(http.MethodPost, outlet+"/menu-items", newItem), http.StatusCreated)
	want(t, staff.Do(http.MethodPatch, outlet, map[string]any{"avgPrepTimeMin": 30}), http.StatusPreconditionRequired)
	want(t, staff.DoWith(http.MethodPatch, outlet, map[string]any{"avgPrepTimeMin": 30}, etag(t, got)), http.StatusForbidden)

	// A pure-veg outlet lists only veg items.
	veg := e.partner(tiffinOwner)
	vegMenu := veg.Do(http.MethodGet, "/api/v1/partner/restaurants/"+tiffinID+"/menu", nil)
	want(t, vegMenu, http.StatusOK)
	vegCat := vegMenu.JSON["categories"].([]any)[0].(map[string]any)["id"]
	want(t, veg.Do(http.MethodPost, "/api/v1/partner/restaurants/"+tiffinID+"/menu-items",
		map[string]any{"categoryId": vegCat, "name": "Egg Dosa", "vegType": "EGG", "price": inr(6000)}), http.StatusBadRequest, "DIET_MISMATCH")
	// A veg item cannot carry a non-veg add-on group.
	group := owner.Do(http.MethodPost, outlet+"/addon-groups", map[string]any{"name": "Extras", "minSelect": 0, "maxSelect": 1,
		"addons": []map[string]any{{"name": "Boiled egg", "price": inr(2000), "vegType": "EGG"}}})
	want(t, group, http.StatusCreated)
	want(t, owner.Do(http.MethodPost, outlet+"/menu-items", map[string]any{"categoryId": catID, "name": "Veg Pulao",
		"vegType": "VEG", "price": inr(15000), "addonGroupIds": []any{group.JSON["id"]}}), http.StatusBadRequest, "DIET_MISMATCH")
	// Another outlet's category is not this outlet's.
	want(t, owner.Do(http.MethodPost, outlet+"/menu-items", map[string]any{"categoryId": vegCat, "name": "Lassi",
		"vegType": "VEG", "price": inr(5000)}), http.StatusBadRequest, "UNKNOWN_CATEGORY")

	// Owner edits the profile with the current version.
	want(t, owner.DoWith(http.MethodPatch, outlet, map[string]any{"avgPrepTimeMin": 30}, etag(t, got)), http.StatusOK, `"avgPrepTimeMin":30`)
	want(t, owner.Do(http.MethodDelete, outlet+"/menu-items/"+itemID, nil), http.StatusNoContent)
	want(t, owner.Do(http.MethodDelete, outlet+"/menu-items/"+itemID, nil), http.StatusNotFound)
}

func TestApplicationRules(t *testing.T) {
	e := newPartnerEnv(t)
	p := e.partner(applicantPhone)
	create := func(body map[string]any) *apptest.Response {
		return p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", body)
	}

	bad := application(false)
	bad["name"] = "City Wine Shop"
	want(t, create(bad), http.StatusBadRequest, "RESTRICTED_TERM")
	bad = application(false)
	bad["cuisineCodes"] = []string{"NOT_A_CUISINE"}
	want(t, create(bad), http.StatusBadRequest, "UNKNOWN_CUISINE")
	bad = application(false)
	bad["extra"] = true
	want(t, create(bad), http.StatusBadRequest)

	// Far from any zone but within 50 km of the city: accepted and flagged.
	near := application(false)
	near["location"] = map[string]any{"lat": 16.95, "lng": 78.0035}
	res := create(near)
	want(t, res, http.StatusCreated, `"outsideServiceArea":true`)
	far := application(false)
	far["location"] = map[string]any{"lat": 12.97, "lng": 77.59}
	want(t, create(far), http.StatusUnprocessableEntity, "OUTSIDE_SERVICE_AREA")

	// At most three open applications per person.
	want(t, create(application(false)), http.StatusCreated)
	want(t, create(application(false)), http.StatusCreated)
	want(t, create(application(false)), http.StatusConflict)

	// The agreement code respects the resend cooldown.
	rid := res.JSON["restaurantId"].(string)
	e.agreementCode(p, rid)
	want(t, p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/agreement-otp", nil), http.StatusTooManyRequests, "OTP_RESEND_TOO_SOON")
	// Someone else's application is not found.
	other := e.partner(outsiderPhone)
	want(t, other.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/agreement-otp", nil), http.StatusNotFound)
}
