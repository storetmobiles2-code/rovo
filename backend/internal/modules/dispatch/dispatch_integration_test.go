//go:build integration

package dispatch_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

const (
	biryani      = "demo-biryani-house"
	biryaniOwner = "+919999900011"
	dish         = "Chicken Dum Biryani"
	applicant    = "+919888811001"
	seededRavi   = "+919999900021"
	seededSaleem = "+919999900022"
)

type env struct {
	*apptest.Env
	t    *testing.T
	seed *seed.Result
}

func setup(t *testing.T) *env {
	e := &env{Env: apptest.New(t), t: t}
	e.seed = e.Seed()
	e.exec(`DELETE FROM restaurant_operating_hours`)
	e.exec(`INSERT INTO restaurant_operating_hours (id, restaurant_id, day_of_week, opens_at, closes_at)
		SELECT gen_random_uuid(), r.id, d, s.o::time, s.c::time FROM restaurants r, generate_series(1, 7) d,
		       (VALUES ('00:00', '12:00'), ('12:00', '00:00')) s(o, c)`)
	e.exec(`UPDATE restaurants SET accepting_orders = true, paused_until = NULL`)
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.DB.Pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("exec %q: %v", sql, err)
	}
}

func (e *env) scalar(sql string, args ...any) string {
	e.t.Helper()
	var s string
	if err := e.DB.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		e.t.Fatalf("query %q: %v", sql, err)
	}
	return s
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

func key() http.Header {
	h := http.Header{}
	h.Set("Idempotency-Key", uuid.NewString())
	return h
}

func (e *env) admin() *apptest.Client {
	e.t.Helper()
	adm := e.seed.Admin
	c := e.Client(apptest.AdminHost)
	login := c.Do(http.MethodPost, "/api/v1/auth/admin/login", map[string]any{"email": adm.Email, "password": adm.Password})
	want(e.t, login, http.StatusOK)
	e.exec(`UPDATE admin_credentials SET totp_last_step = NULL`)
	want(e.t, c.Do(http.MethodPost, "/api/v1/auth/admin/mfa", map[string]any{"mfaToken": login.JSON["mfaToken"], "totp": e.totp()}), http.StatusOK)
	return c
}

func (e *env) totp() string {
	e.t.Helper()
	code, err := auth.TOTPCode(e.seed.Admin.TOTPSecret, time.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	return code
}

func (e *env) rider(phone string) *apptest.Client {
	c := e.Client(apptest.RiderHost)
	c.Login(phone)
	return c
}

var here = map[string]any{"lat": 16.7400, "lng": 78.0000}

func online(t *testing.T, c *apptest.Client) {
	t.Helper()
	want(t, c.Do(http.MethodPut, "/api/v1/rider/availability", map[string]any{"state": "AVAILABLE", "location": here}),
		http.StatusOK, `"state":"AVAILABLE"`)
}

type customer struct {
	c    *apptest.Client
	addr uuid.UUID
}

func (e *env) customer(phone string) customer {
	e.t.Helper()
	c := e.Client(apptest.CustomerHost)
	res := c.Login(phone)
	id := uuid.MustParse(res.JSON["user"].(map[string]any)["id"].(string))
	e.exec(`UPDATE users SET full_name = 'Asha Rani' WHERE id = $1`, id)
	addr := uuid.New()
	e.exec(`INSERT INTO customer_addresses (id, user_id, city_id, label, house_no, landmark, city_name, state_name, pin_code, location)
		VALUES ($1, $2, $3, 'HOME', '4-1-12', 'Near the demo temple', 'Mahabubnagar', 'Telangana', '509001',
		        ST_SetSRID(ST_MakePoint(78.0200, 16.7480), 4326)::geography)`, addr, id, seed.ID("city", seed.CityCode))
	return customer{c: c, addr: addr}
}

func restaurantID() string { return seed.ID("restaurant", biryani).String() }

func partnerPath(orderID, action string) string {
	return "/api/v1/partner/restaurants/" + restaurantID() + "/orders/" + orderID + "/" + action
}

// acceptedOrder places a COD order for one biryani and has the outlet accept it.
func (e *env) acceptedOrder(cu customer, owner *apptest.Client) (orderID string, total float64) {
	e.t.Helper()
	q := cu.c.Do(http.MethodPost, "/api/v1/cart/quote", map[string]any{
		"restaurantId": restaurantID(), "addressId": cu.addr.String(), "paymentMethod": "COD",
		"lines": []map[string]any{{"menuItemId": seed.ID("menu_item", biryani+"/"+dish).String(), "quantity": 1}},
	})
	want(e.t, q, http.StatusOK)
	placed := cu.c.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": q.JSON["quoteId"]}, key())
	want(e.t, placed, http.StatusCreated)
	o := placed.JSON["order"].(map[string]any)
	orderID = o["id"].(string)
	total = o["total"].(map[string]any)["amountPaise"].(float64)
	h := key()
	h.Set("If-Match", `"v1"`)
	want(e.t, owner.DoWith(http.MethodPost, partnerPath(orderID, "accept"), map[string]any{"prepTimeMinutes": 20}, h), http.StatusOK)
	return orderID, total
}

func (e *env) deliveryOf(orderID string) string {
	return e.scalar(`SELECT id::text FROM deliveries WHERE order_id = $1`, orderID)
}

func step(c *apptest.Client, deliveryID, milestone string, extra map[string]any) *apptest.Response {
	body := map[string]any{"clientEventId": uuid.NewString(), "occurredAt": time.Now().UTC().Format(time.RFC3339), "location": here}
	for k, v := range extra {
		body[k] = v
	}
	return c.Do(http.MethodPost, "/api/v1/rider/deliveries/"+deliveryID+"/"+milestone, body)
}

func application() map[string]any {
	return map[string]any{
		"cityId": seed.ID("city", seed.CityCode).String(), "vehicleType": "SCOOTER", "vehicleRegNo": "ts 07 ab 1234",
		"emergencyContact": map[string]any{"name": "Fatima", "phone": "+919876500001"}, "adultDeclaration": true,
		"gigRegistration": map[string]any{"legalName": "Imran Khan", "dateOfBirth": "1998-04-02", "gender": "MALE",
			"residentialState": "Telangana", "residentialDistrict": "Mahabubnagar", "portalWorkerId": "ESHRAM12345678"},
	}
}

func TestRiderApplyAssignDeliver(t *testing.T) {
	e := setup(t)

	// A new person applies from the rider app.
	r := e.rider(applicant)
	want(t, r.Do(http.MethodGet, "/api/v1/rider/me", nil), http.StatusNotFound)
	young := application()
	young["gigRegistration"].(map[string]any)["dateOfBirth"] = time.Now().AddDate(-17, 0, 0).Format(time.DateOnly)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications", young), http.StatusBadRequest, "UNDERAGE")
	noReg := application()
	noReg["vehicleRegNo"] = nil
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications", noReg), http.StatusBadRequest, "vehicleRegNo")
	applied := r.Do(http.MethodPost, "/api/v1/rider/applications", application())
	want(t, applied, http.StatusCreated, `"status":"APPLIED"`, `"vehicleRegNo":"TS07AB1234"`, `"portalWorkerIdLast4":"5678"`)
	riderID := applied.JSON["riderId"].(string)
	if enc := e.scalar(`SELECT encode(ss_portal_id_enc, 'escape') FROM riders WHERE id = $1`, riderID); strings.Contains(enc, "ESHRAM") {
		t.Errorf("portal id stored in clear")
	}
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications", application()), http.StatusOK, `"status":"APPLIED"`)
	e.fileRequiredDocs(r)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications/submit", nil), http.StatusOK, `"status":"UNDER_REVIEW"`)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications", application()), http.StatusConflict)
	want(t, r.Do(http.MethodPut, "/api/v1/rider/availability", map[string]any{"state": "AVAILABLE", "location": here}),
		http.StatusForbidden, "RIDER_NOT_ELIGIBLE")
	// The routes are invisible on other hosts.
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/rider/me", nil), http.StatusNotFound)

	// Ops approve with a fresh step-up; the person becomes a rider without signing in again.
	a := e.admin()
	want(t, a.Do(http.MethodGet, "/api/v1/admin/riders?status=UNDER_REVIEW", nil), http.StatusOK, riderID, `"name"`)
	e.approveDocs(a, riderID)
	e.exec(`UPDATE sessions SET step_up_at = NULL WHERE user_id = $1`, e.seed.Admin.UserID)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/approve", nil), http.StatusUnauthorized, "STEP_UP_REQUIRED")
	e.exec(`UPDATE admin_credentials SET totp_last_step = NULL`)
	want(t, a.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": e.totp()}), http.StatusOK)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/approve", nil), http.StatusOK,
		`"status":"ACTIVE"`, `"amountPaise":200000`, `"state":"OFFLINE"`)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/approve", nil), http.StatusConflict)
	if n := e.scalar(`SELECT count(*)::text FROM user_roles ur JOIN riders r ON r.user_id = ur.user_id
		WHERE r.id = $1 AND ur.role = 'RIDER' AND ur.revoked_at IS NULL`, riderID); n != "1" {
		t.Errorf("rider roles = %s", n)
	}
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE action = 'rider.approve'`); n != "1" {
		t.Errorf("approve audits = %s", n)
	}
	online(t, r)

	// The outlet accepts a cash order: its delivery waits for a rider.
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	cu := e.customer("+919876522001")
	orderID, total := e.acceptedOrder(cu, owner)
	did := e.deliveryOf(orderID)
	if got := e.scalar(`SELECT status || ':' || cod_amount_paise FROM deliveries WHERE id = $1`, did); got != "UNASSIGNED:"+itoa(total) {
		t.Errorf("delivery = %s, total %v", got, total)
	}
	board := a.Do(http.MethodGet, "/api/v1/admin/deliveries", nil)
	want(t, board, http.StatusOK, did, `"status":"UNASSIGNED"`, `"restaurantName":"Demo Biryani House"`)

	// Assignment checks the rider is online, then hands the delivery over.
	ravi := seed.ID("rider", seededRavi).String()
	assign := func(rid string, override bool) *apptest.Response {
		return a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+did+"/assign",
			map[string]any{"riderId": rid, "reason": "Closest rider", "overrideCashLimit": override}, key())
	}
	want(t, assign(ravi, false), http.StatusUnprocessableEntity, "RIDER_NOT_ONLINE")
	want(t, assign(riderID, false), http.StatusOK, `"status":"ASSIGNED"`, `"name":`)
	want(t, assign(riderID, false), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")
	if s := e.scalar(`SELECT state FROM rider_availability WHERE rider_id = $1`, riderID); s != "ON_DELIVERY" {
		t.Errorf("rider state = %s", s)
	}

	// The rider sees it with a way to call the restaurant, but not the customer yet.
	act := r.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil)
	want(t, act, http.StatusOK, `"status":"ASSIGNED"`, `"customerFirstName":"Asha"`, `"contactPhone":null`)
	if act.JSON["pickup"].(map[string]any)["phone"] == nil {
		t.Errorf("no restaurant phone before pickup: %s", act.Body)
	}
	want(t, r.Do(http.MethodPut, "/api/v1/rider/availability", map[string]any{"state": "OFFLINE", "location": here}),
		http.StatusConflict, "RIDER_HAS_ACTIVE_DELIVERY")
	other := e.rider(seededSaleem)
	want(t, other.Do(http.MethodGet, "/api/v1/rider/deliveries/"+did, nil), http.StatusNotFound)
	want(t, step(other, did, "arrived-at-restaurant", nil), http.StatusNotFound)

	// The food is not being cooked yet, so it cannot be picked up.
	want(t, step(r, did, "picked-up", nil), http.StatusConflict, "ORDER_INVALID_TRANSITION")
	h := key()
	h.Set("If-Match", `"v2"`)
	want(t, owner.DoWith(http.MethodPost, partnerPath(orderID, "start-preparing"), nil, h), http.StatusOK)
	want(t, step(r, did, "arrived-at-restaurant", nil), http.StatusOK, `"status":"AT_RESTAURANT"`)
	want(t, step(r, did, "arrived-at-restaurant", nil), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")

	// Pickup moves the order (skipping READY) and swaps which number the rider can call. A
	// retried tap is answered, not applied twice.
	ev := uuid.NewString()
	pick := map[string]any{"clientEventId": ev, "occurredAt": time.Now().UTC().Format(time.RFC3339), "location": here}
	picked := r.Do(http.MethodPost, "/api/v1/rider/deliveries/"+did+"/picked-up", pick)
	want(t, picked, http.StatusOK, `"status":"PICKED_UP"`, `"orderStatus":"PICKED_UP"`, `"phone":null`)
	if picked.JSON["drop"].(map[string]any)["contactPhone"] != "+919876522001" {
		t.Errorf("no customer phone after pickup: %s", picked.Body)
	}
	want(t, r.Do(http.MethodPost, "/api/v1/rider/deliveries/"+did+"/picked-up", pick), http.StatusOK, `"status":"PICKED_UP"`)
	if n := e.scalar(`SELECT count(*)::text FROM delivery_status_history WHERE delivery_id = $1 AND to_status = 'PICKED_UP'`, did); n != "1" {
		t.Errorf("pickups = %s", n)
	}
	if s := e.scalar(`SELECT restaurant_skipped_ready::text FROM deliveries WHERE id = $1`, did); s != "true" {
		t.Errorf("skipped ready = %s", s)
	}
	want(t, a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+did+"/unassign", map[string]any{"reason": "Too late"}, key()),
		http.StatusConflict, "DELIVERY_INVALID_TRANSITION")

	// Handover needs the exact cash.
	want(t, step(r, did, "delivered", nil), http.StatusUnprocessableEntity, "COD_AMOUNT_MISMATCH")
	want(t, step(r, did, "delivered", map[string]any{"codCollected": map[string]any{"amountPaise": total - 100, "currency": "INR"}}),
		http.StatusUnprocessableEntity, "COD_AMOUNT_MISMATCH")
	done := step(r, did, "delivered", map[string]any{"codCollected": map[string]any{"amountPaise": total, "currency": "INR"}})
	want(t, done, http.StatusOK, `"status":"DELIVERED"`, `"orderStatus":"DELIVERED"`, `"contactPhone":null`)
	if got := e.scalar(`SELECT status || ':' || payment_status FROM orders WHERE id = $1`, orderID); got != "DELIVERED:COD_COLLECTED" {
		t.Errorf("order = %s", got)
	}
	me := r.Do(http.MethodGet, "/api/v1/rider/me", nil)
	want(t, me, http.StatusOK, `"state":"AVAILABLE"`, `"activeDeliveryCount":0`)
	want(t, r.Do(http.MethodGet, "/api/v1/rider/cash", nil), http.StatusOK, `"amountPaise":`+itoa(total))
	want(t, r.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil), http.StatusOK, "null")

	// The rider hands the cash in; ops record it.
	adj := func(paise float64) *apptest.Response {
		return a.DoWith(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/cash-adjustments",
			map[string]any{"amount": map[string]any{"amountPaise": paise, "currency": "INR"}, "direction": "DECREASE", "reason": "Cash handed in at the office"}, key())
	}
	want(t, adj(total+1), http.StatusUnprocessableEntity)
	want(t, adj(total), http.StatusOK, `"cashInHand":{"amountPaise":0`)
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE action IN ('delivery.assign', 'rider.cash_adjust')`); n != "2" {
		t.Errorf("audits = %s", n)
	}
}

func TestAssignCashLimitUnassignCancel(t *testing.T) {
	e := setup(t)
	a := e.admin()
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	saleem := seed.ID("rider", seededSaleem).String()
	r := e.rider(seededSaleem)
	online(t, r)
	e.exec(`UPDATE rider_availability SET cash_in_hand_paise = 199500 WHERE rider_id = $1`, saleem)

	cu := e.customer("+919876522002")
	orderID, _ := e.acceptedOrder(cu, owner)
	did := e.deliveryOf(orderID)
	assign := func(override bool) *apptest.Response {
		return a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+did+"/assign",
			map[string]any{"riderId": saleem, "reason": "Only rider nearby", "overrideCashLimit": override}, key())
	}
	want(t, assign(false), http.StatusUnprocessableEntity, "RIDER_CASH_LIMIT_REACHED")
	want(t, assign(true), http.StatusOK, `"status":"ASSIGNED"`)

	// Unassign before pickup frees the rider and puts the delivery back on the board.
	want(t, a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+did+"/unassign", map[string]any{"reason": "Rider's bike broke down"}, key()),
		http.StatusOK, `"status":"UNASSIGNED"`, `"rider":null`)
	if s := e.scalar(`SELECT state FROM rider_availability WHERE rider_id = $1`, saleem); s != "AVAILABLE" {
		t.Errorf("rider after unassign = %s", s)
	}
	want(t, r.Do(http.MethodGet, "/api/v1/rider/deliveries/"+did, nil), http.StatusNotFound)
	want(t, assign(true), http.StatusOK, `"status":"ASSIGNED"`)

	// The customer cancels inside the grace window: the delivery is cancelled and the rider freed.
	want(t, cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+orderID+"/cancel", map[string]any{"reasonCode": "CUSTOMER_CHANGED_MIND"}, key()),
		http.StatusOK, `"status":"CANCELLED"`)
	if got := e.scalar(`SELECT status FROM deliveries WHERE id = $1`, did); got != "CANCELLED" {
		t.Errorf("delivery = %s", got)
	}
	if s := e.scalar(`SELECT state || ':' || active_delivery_count FROM rider_availability WHERE rider_id = $1`, saleem); s != "AVAILABLE:0" {
		t.Errorf("rider after cancel = %s", s)
	}
	want(t, r.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil), http.StatusOK, "null")

	// A suspended rider cannot work; a rider on a delivery cannot be suspended.
	e.exec(`UPDATE admin_credentials SET totp_last_step = NULL`)
	want(t, a.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": e.totp()}), http.StatusOK)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+saleem+"/suspend", map[string]any{"reasonCode": "OTHER"}), http.StatusBadRequest)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+saleem+"/suspend", map[string]any{"reasonCode": "CASH_NOT_DEPOSITED"}),
		http.StatusOK, `"status":"SUSPENDED"`, `"state":"OFFLINE"`)
	want(t, r.Do(http.MethodPut, "/api/v1/rider/availability", map[string]any{"state": "AVAILABLE", "location": here}),
		http.StatusForbidden, "RIDER_NOT_ELIGIBLE")
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+saleem+"/reinstate", map[string]any{"reason": "Cash deposited"}),
		http.StatusOK, `"status":"ACTIVE"`)
	online(t, r)
}

func itoa(f float64) string { return strconv.FormatInt(int64(f), 10) }
