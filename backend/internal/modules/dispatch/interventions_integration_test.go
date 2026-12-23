//go:build integration

package dispatch_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

// adminAs signs the seeded admin in again holding only role, in city (Nil = every city).
func (e *env) adminAs(role string, city uuid.UUID) *apptest.Client {
	e.t.Helper()
	var scope *uuid.UUID
	if city != uuid.Nil {
		scope = &city
	}
	e.exec(`UPDATE user_roles SET role = $2, city_id = $3 WHERE user_id = $1 AND role LIKE 'ADMIN%'`, e.seed.Admin.UserID, role, scope)
	return e.admin()
}

func (e *env) otherCity() uuid.UUID {
	id := uuid.New()
	e.exec(`INSERT INTO cities (id, code, slug, name, state_name, gst_state_code, centroid)
		VALUES ($1, 'OTHER', 'other', 'Other', 'Telangana', '36', ST_SetSRID(ST_MakePoint(78.4, 17.4), 4326)::geography)`, id)
	return id
}

func (e *env) noStepUp() {
	e.exec(`UPDATE sessions SET step_up_at = NULL WHERE user_id = $1`, e.seed.Admin.UserID)
}

// run is one order in flight with the people around it.
type run struct {
	*env
	a, owner, r *apptest.Client
	cu          customer
	rider       string
	order, did  string
	total       float64
}

// newRun has an order accepted by the outlet, with Ravi online.
func (e *env) newRun(phone string) *run {
	e.t.Helper()
	x := &run{env: e, a: e.admin(), owner: e.Client(apptest.RestaurantHost), r: e.rider(seededRavi),
		rider: seed.ID("rider", seededRavi).String(), cu: e.customer(phone)}
	x.owner.Login(biryaniOwner)
	online(e.t, x.r)
	x.next()
	return x
}

// next has the customer place another order, accepted by the outlet.
func (x *run) next() {
	x.t.Helper()
	x.order, x.total = x.acceptedOrder(x.cu, x.owner)
	x.did = x.deliveryOf(x.order)
}

func (x *run) assign() {
	x.t.Helper()
	want(x.t, x.a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+x.did+"/assign",
		map[string]any{"riderId": x.rider, "reason": "Nearest"}, key()), http.StatusOK)
}

func (x *run) prepare() {
	x.t.Helper()
	h := key()
	h.Set("If-Match", `"v2"`)
	want(x.t, x.owner.DoWith(http.MethodPost, partnerPath(x.order, "start-preparing"), nil, h), http.StatusOK)
}

func (x *run) steps(names ...string) {
	x.t.Helper()
	for _, n := range names {
		want(x.t, step(x.r, x.did, n, nil), http.StatusOK)
	}
}

// atDoor takes the order to the customer's door.
func (x *run) atDoor() {
	x.t.Helper()
	x.assign()
	x.prepare()
	x.steps("arrived-at-restaurant", "picked-up", "arrived-at-drop")
}

func (x *run) cancel(c *apptest.Client, reason, fault, note string, h http.Header) *apptest.Response {
	body := map[string]any{"reasonCode": reason, "faultParty": fault, "refundPolicy": "NONE"}
	if note != "" {
		body["note"] = note
	}
	return c.DoWith(http.MethodPost, "/api/v1/admin/orders/"+x.order+"/cancel", body, h)
}

func (x *run) report(reason, note string, h http.Header) *apptest.Response {
	body := map[string]any{"reasonCode": reason}
	if note != "" {
		body["note"] = note
	}
	return x.r.DoWith(http.MethodPost, "/api/v1/rider/deliveries/"+x.did+"/undeliverable-requests", body, h)
}

func (x *run) decide(c *apptest.Client, verb string, body map[string]any, h http.Header) *apptest.Response {
	return c.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+x.did+"/undeliverable/"+verb, body, h)
}

func (x *run) food() float64 {
	x.t.Helper()
	var n float64
	for _, c := range x.scalar(`SELECT (item_total_paise + packaging_paise - discount_restaurant_paise)::text FROM orders WHERE id = $1`, x.order) {
		n = n*10 + float64(c-'0')
	}
	return n
}

func (x *run) riderState() string {
	x.t.Helper()
	return x.scalar(`SELECT state || ':' || active_delivery_count || ':' || cash_in_hand_paise FROM rider_availability WHERE rider_id = $1`, x.rider)
}

func (x *run) orderState() string {
	x.t.Helper()
	return x.scalar(`SELECT status || ':' || payment_status || ':' || coalesce(fault_party, '-') || ':' || coalesce(restaurant_net_paise, -1)
		FROM orders WHERE id = $1`, x.order)
}

func (x *run) strikes() string {
	x.t.Helper()
	return x.scalar(`SELECT coalesce((SELECT cod_strike_count || ':' || cod_status FROM customer_profiles p JOIN orders o ON o.customer_id = p.user_id
		WHERE o.id = $1), '0:ENABLED')`, x.order)
}

func eq(t *testing.T, what, got, wantV string) {
	t.Helper()
	if got != wantV {
		t.Errorf("%s = %s, want %s", what, got, wantV)
	}
}

func TestAdminCancelRulesRolesAndMoney(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544001")
	x.assign()

	// The request is checked before anything changes.
	want(t, x.cancel(x.a, "NO_RIDER_AVAILABLE", "PLATFORM", "", http.Header{}), http.StatusBadRequest, "IDEMPOTENCY_KEY_REQUIRED")
	want(t, x.cancel(x.a, "CUSTOMER_CHANGED_MIND", "CUSTOMER", "", key()), http.StatusUnprocessableEntity, "REASON_CODE_INVALID", "ADMIN_OTHER")
	want(t, x.cancel(x.a, "RESTAURANT_CANNOT_FULFIL", "RESTAURANT", "", key()), http.StatusBadRequest, `"field":"note"`)
	want(t, x.cancel(x.a, "NO_RIDER_AVAILABLE", "SOMEONE", "", key()), http.StatusBadRequest, `"field":"faultParty"`)
	want(t, x.a.DoWith(http.MethodPost, "/api/v1/admin/orders/"+x.order+"/cancel",
		map[string]any{"reasonCode": "NO_RIDER_AVAILABLE", "faultParty": "PLATFORM", "refundPolicy": "FULL"}, key()), http.StatusBadRequest, "refundPolicy")
	want(t, x.cancel(e.Client(apptest.CustomerHost), "NO_RIDER_AVAILABLE", "PLATFORM", "", key()), http.StatusNotFound)
	want(t, x.cancel(x.cu.c, "NO_RIDER_AVAILABLE", "PLATFORM", "", key()), http.StatusNotFound)

	// Finance cannot cancel, and an admin of another city does not see the order.
	fin := e.adminAs("ADMIN_FINANCE", uuid.Nil)
	want(t, x.cancel(fin, "NO_RIDER_AVAILABLE", "PLATFORM", "", key()), http.StatusForbidden)
	away := e.adminAs("ADMIN_OPS", e.otherCity())
	want(t, x.cancel(away, "NO_RIDER_AVAILABLE", "PLATFORM", "", key()), http.StatusNotFound)
	eq(t, "order", x.scalar(`SELECT status FROM orders WHERE id = $1`, x.order), "ACCEPTED")

	// Support may cancel before pickup. The rider is freed, nothing is owed before cooking starts,
	// and a retried request is answered once.
	sup := e.adminAs("ADMIN_SUPPORT", seed.ID("city", seed.CityCode))
	h := key()
	want(t, x.cancel(sup, "NO_RIDER_AVAILABLE", "PLATFORM", "", h), http.StatusOK,
		`"status":"CANCELLED"`, `"faultParty":"PLATFORM"`, `"restaurantOwed":{"amountPaise":0`)
	want(t, x.cancel(sup, "NO_RIDER_AVAILABLE", "PLATFORM", "", h), http.StatusOK, `"status":"CANCELLED"`)
	want(t, x.cancel(sup, "NO_RIDER_AVAILABLE", "PLATFORM", "", key()), http.StatusConflict, "ORDER_NOT_CANCELLABLE")
	eq(t, "order", x.orderState(), "CANCELLED:UNPAID:PLATFORM:0")
	eq(t, "delivery", x.scalar(`SELECT status || ':' || close_reason_code FROM deliveries WHERE id = $1`, x.did), "CANCELLED:ORDER_CANCELLED")
	eq(t, "rider", x.riderState(), "AVAILABLE:0:0")
	eq(t, "history", x.scalar(`SELECT actor_type || ':' || actor_role || ':' || reason_code FROM order_status_history
		WHERE order_id = $1 AND to_status = 'CANCELLED'`, x.order), "ADMIN:ADMIN_SUPPORT:NO_RIDER_AVAILABLE")
	eq(t, "audits", x.scalar(`SELECT count(*)::text FROM audit_logs WHERE action = 'order.cancel' AND resource_id = $1`, x.order), "1")

	// Once the kitchen has started, the restaurant is paid for the food with the commission waived,
	// and an order that failed through the customer is a strike.
	x.a = e.adminAs("ADMIN_OPS", uuid.Nil)
	x.next()
	x.prepare()
	want(t, x.cancel(x.a, "CUSTOMER_REQUEST_AFTER_GRACE", "CUSTOMER", "Asked by phone", key()), http.StatusOK,
		`"restaurantOwed":{"amountPaise":`+itoa(x.food()))
	eq(t, "order", x.orderState(), "CANCELLED:UNPAID:CUSTOMER:"+itoa(x.food()))
	eq(t, "strikes", x.strikes(), "1:ENABLED")
	want(t, x.owner.Do(http.MethodGet, "/api/v1/partner/restaurants/"+restaurantID()+"/orders?view=HISTORY", nil), http.StatusOK,
		`"net":{"amountPaise":`+itoa(x.food()), `"net":{"amountPaise":0`)
	want(t, x.a.Do(http.MethodGet, "/api/v1/admin/orders/"+x.order, nil), http.StatusOK,
		`"cancelNote":"Asked by phone"`, `"faultParty":"CUSTOMER"`, `"cancelledByRole":"ADMIN"`)

	// The restaurant's own fault pays nothing, and compensation cannot be forced where none is due.
	x.next()
	x.prepare()
	body := map[string]any{"reasonCode": "RESTAURANT_CANNOT_FULFIL", "faultParty": "RESTAURANT", "refundPolicy": "NONE",
		"note": "Gas ran out", "restaurantCompensation": true}
	path := "/api/v1/admin/orders/" + x.order + "/cancel"
	want(t, x.a.DoWith(http.MethodPost, path, body, key()), http.StatusBadRequest, "restaurantCompensation")
	delete(body, "restaurantCompensation")
	want(t, x.a.DoWith(http.MethodPost, path, body, key()), http.StatusOK, `"restaurantOwed":{"amountPaise":0`)

	// Fraud is not named to the customer or the outlet.
	x.next()
	want(t, x.cancel(x.a, "FRAUD_SUSPECTED", "NONE", "Same number, many orders", key()), http.StatusOK)
	res := x.cu.c.Do(http.MethodGet, "/api/v1/orders/"+x.order, nil)
	want(t, res, http.StatusOK, `"status":"CANCELLED"`, `"cancelReasonCode":"ADMIN_OTHER"`)
	if strings.Contains(res.Body.String(), "FRAUD") || strings.Contains(res.Body.String(), "many orders") {
		t.Errorf("customer sees the ops reason: %s", res.Body)
	}
}

func TestAdminCancelAfterPickupNeedsOpsAndStepUp(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544002")
	x.assign()
	x.prepare()
	x.steps("picked-up")

	sup := e.adminAs("ADMIN_SUPPORT", uuid.Nil)
	want(t, x.cancel(sup, "RIDER_ACCIDENT", "RIDER", "Bike slipped", key()), http.StatusForbidden)
	x.a = e.adminAs("ADMIN_OPS", uuid.Nil)
	e.noStepUp()
	want(t, x.cancel(x.a, "RIDER_ACCIDENT", "RIDER", "Bike slipped", key()), http.StatusUnauthorized, "STEP_UP_REQUIRED")
	eq(t, "order", x.scalar(`SELECT status FROM orders WHERE id = $1`, x.order), "PICKED_UP")
	e.stepUp(x.a)
	want(t, x.cancel(x.a, "RIDER_ACCIDENT", "RIDER", "Bike slipped", key()), http.StatusOK, `"status":"CANCELLED"`)
	eq(t, "order", x.orderState(), "CANCELLED:COD_NOT_COLLECTED:RIDER:"+itoa(x.food()))
	eq(t, "rider", x.riderState(), "AVAILABLE:0:0")
	want(t, step(x.r, x.did, "arrived-at-drop", nil), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")

	// The customer hears of it; the outlet is not told to stop cooking food that has left.
	e.runAlerts()
	eq(t, "customer alert", x.scalar(`SELECT count(*)::text FROM outbound_messages WHERE order_id = $1 AND template = 'rovo_order_cancelled'`, x.order), "1")
	eq(t, "shop alert", x.scalar(`SELECT count(*)::text FROM outbound_messages WHERE order_id = $1 AND template = 'rovo_order_cancelled_shop'`, x.order), "0")
}

func TestAcceptAndReadyOnBehalf(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544003")
	place := func() string {
		q := x.cu.c.Do(http.MethodPost, "/api/v1/cart/quote", map[string]any{
			"restaurantId": restaurantID(), "addressId": x.cu.addr.String(), "paymentMethod": "COD",
			"lines": []map[string]any{{"menuItemId": seed.ID("menu_item", biryani+"/"+dish).String(), "quantity": 1}},
		})
		want(t, q, http.StatusOK)
		p := x.cu.c.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": q.JSON["quoteId"]}, key())
		want(t, p, http.StatusCreated)
		return p.JSON["order"].(map[string]any)["id"].(string)
	}
	do := func(c *apptest.Client, id, verb string, body map[string]any, h http.Header) *apptest.Response {
		return c.DoWith(http.MethodPost, "/api/v1/admin/orders/"+id+"/"+verb, body, h)
	}
	id := place()
	ok := map[string]any{"prepTimeMinutes": 25, "reason": "Owner confirmed by phone"}

	sup := e.adminAs("ADMIN_SUPPORT", uuid.Nil)
	want(t, do(sup, id, "accept-on-behalf", ok, key()), http.StatusForbidden)
	away := e.adminAs("ADMIN_OPS", e.otherCity())
	want(t, do(away, id, "accept-on-behalf", ok, key()), http.StatusNotFound)
	a := e.adminAs("ADMIN_OPS", seed.ID("city", seed.CityCode))
	want(t, do(a, id, "ready-on-behalf", map[string]any{"reason": "Food is ready"}, key()), http.StatusConflict, "ORDER_INVALID_TRANSITION")
	want(t, do(a, id, "accept-on-behalf", map[string]any{"prepTimeMinutes": 3, "reason": "Phone"}, key()), http.StatusBadRequest, "prepTimeMinutes")
	want(t, do(a, id, "accept-on-behalf", map[string]any{"prepTimeMinutes": 20, "reason": " "}, key()), http.StatusBadRequest, `"field":"reason"`)
	h := key()
	want(t, do(a, id, "accept-on-behalf", ok, h), http.StatusOK, `"status":"ACCEPTED"`)
	want(t, do(a, id, "accept-on-behalf", ok, h), http.StatusOK, `"status":"ACCEPTED"`)
	want(t, do(a, id, "accept-on-behalf", ok, key()), http.StatusConflict, "ORDER_INVALID_TRANSITION")
	eq(t, "delivery", e.scalar(`SELECT status FROM deliveries WHERE order_id = $1`, id), "UNASSIGNED")
	eq(t, "history", e.scalar(`SELECT actor_type || ':' || (metadata->>'onBehalfOf') || ':' || reason_text FROM order_status_history
		WHERE order_id = $1 AND to_status = 'ACCEPTED'`, id), "ADMIN:RESTAURANT:Owner confirmed by phone")

	want(t, do(a, id, "ready-on-behalf", map[string]any{"reason": "Food is ready"}, key()), http.StatusOK, `"status":"READY_FOR_PICKUP"`)
	eq(t, "steps", e.scalar(`SELECT string_agg(to_status, ',' ORDER BY seq) FROM order_status_history WHERE order_id = $1`, id),
		"PLACED,ACCEPTED,PREPARING,READY_FOR_PICKUP")
	eq(t, "audits", e.scalar(`SELECT string_agg(action, ',' ORDER BY occurred_at) FROM audit_logs WHERE resource_id = $1`, id),
		"order.accept_on_behalf,order.ready_on_behalf")

	late := place()
	e.exec(`UPDATE orders SET placed_at = placed_at - interval '181 seconds' WHERE id = $1`, late)
	want(t, do(a, late, "accept-on-behalf", ok, key()), http.StatusConflict, "ACCEPT_WINDOW_CLOSED")
}

func TestUndeliverableRetryThenFail(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544004")
	x.assign()
	x.prepare()
	call := func(h http.Header) *apptest.Response {
		return x.r.DoWith(http.MethodPost, "/api/v1/rider/deliveries/"+x.did+"/call-attempts", map[string]any{"location": here}, h)
	}
	want(t, call(key()), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")
	x.steps("picked-up")
	want(t, x.report("CUSTOMER_REFUSED", "", key()), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")
	x.steps("arrived-at-drop")

	// "Cannot be reached" needs two calls and ten minutes at the door; a retried tap counts once.
	want(t, x.report("NOT_A_REASON", "", key()), http.StatusUnprocessableEntity, "REASON_CODE_INVALID")
	want(t, x.report("UNSAFE_LOCATION", "", key()), http.StatusBadRequest, `"field":"note"`)
	want(t, x.report("CUSTOMER_UNREACHABLE", "", key()), http.StatusUnprocessableEntity, "UNDELIVERABLE_PRECONDITION")
	h := key()
	want(t, call(h), http.StatusOK, `"callAttempts":1`)
	want(t, call(h), http.StatusOK, `"callAttempts":1`)
	want(t, call(key()), http.StatusOK, `"callAttempts":2`)
	want(t, x.report("CUSTOMER_UNREACHABLE", "", key()), http.StatusUnprocessableEntity, "UNDELIVERABLE_PRECONDITION")
	e.exec(`UPDATE deliveries SET at_drop_at = at_drop_at - interval '10 minutes' WHERE id = $1`, x.did)
	other := e.rider(seededSaleem)
	want(t, other.DoWith(http.MethodPost, "/api/v1/rider/deliveries/"+x.did+"/undeliverable-requests",
		map[string]any{"reasonCode": "CUSTOMER_REFUSED"}, key()), http.StatusNotFound)
	h = key()
	res := x.report("CUSTOMER_UNREACHABLE", "Nobody opens the gate", h)
	want(t, res, http.StatusOK, `"status":"AT_DROP"`, `"reasonCode":"CUSTOMER_UNREACHABLE"`, `"callAttempts":2`)
	want(t, x.report("CUSTOMER_UNREACHABLE", "Nobody opens the gate", h), http.StatusOK, `"status":"AT_DROP"`)
	want(t, x.report("CUSTOMER_REFUSED", "", key()), http.StatusConflict, "UNDELIVERABLE_REQUEST_OPEN")

	// While the request is open the rider cannot hand over; ops see it on the board.
	cash := map[string]any{"codCollected": map[string]any{"amountPaise": x.total, "currency": "INR"}}
	want(t, step(x.r, x.did, "delivered", cash), http.StatusConflict, "UNDELIVERABLE_REQUEST_OPEN")
	want(t, x.a.Do(http.MethodGet, "/api/v1/admin/deliveries", nil), http.StatusOK,
		`"undeliverableRequest":{"reasonCode":"CUSTOMER_UNREACHABLE","note":"Nobody opens the gate"`)

	// Finance cannot decide; another city's ops do not see it. Support asks for another try.
	fin := e.adminAs("ADMIN_FINANCE", uuid.Nil)
	want(t, x.decide(fin, "reject", map[string]any{"note": "Try again"}, key()), http.StatusForbidden)
	away := e.adminAs("ADMIN_OPS", e.otherCity())
	want(t, x.decide(away, "confirm", map[string]any{"faultParty": "CUSTOMER"}, key()), http.StatusNotFound)
	sup := e.adminAs("ADMIN_SUPPORT", uuid.Nil)
	want(t, sup.Do(http.MethodGet, "/api/v1/admin/orders/"+x.order, nil), http.StatusOK, `"deliveryId":"`+x.did, `"callAttempts":2`)
	want(t, x.decide(sup, "reject", map[string]any{"note": ""}, key()), http.StatusBadRequest)
	want(t, x.decide(sup, "reject", map[string]any{"note": "They are coming down now"}, key()), http.StatusOK,
		`"undeliverableRequest":null`, `"phone":null`)
	want(t, x.decide(sup, "confirm", map[string]any{"faultParty": "CUSTOMER"}, key()), http.StatusConflict, "DELIVERY_INVALID_TRANSITION")
	act := x.r.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil)
	want(t, act, http.StatusOK, `"reply":"They are coming down now"`, `"request":null`)
	if n := len(act.JSON["milestones"].([]any)); n != 4 { // assigned, picked up, at the door, and waiting for a rider
		t.Errorf("milestones = %d: %s", n, act.Body)
	}

	// The second report is confirmed: the delivery fails, the rider is free with no cash, the order
	// is closed and the restaurant settled as if it had been delivered.
	want(t, x.report("CUSTOMER_REFUSED", "", key()), http.StatusOK)
	h = key()
	fail := map[string]any{"faultParty": "CUSTOMER", "note": "Refused at the door"}
	want(t, x.decide(sup, "confirm", map[string]any{"faultParty": "ANYONE"}, key()), http.StatusBadRequest)
	want(t, x.decide(sup, "confirm", fail, h), http.StatusOK, `"status":"FAILED"`, `"orderStatus":"UNDELIVERABLE"`)
	want(t, x.decide(sup, "confirm", fail, h), http.StatusOK, `"status":"FAILED"`)
	eq(t, "strikes", x.strikes(), "1:ENABLED")
	eq(t, "rider", x.riderState(), "AVAILABLE:0:0")
	food := int64(x.food())
	var bps int64
	for _, c := range x.scalar(`SELECT commission_bps::text FROM orders WHERE id = $1`, x.order) {
		bps = bps*10 + int64(c-'0')
	}
	net := food - (food*bps+5000)/10000
	eq(t, "order", x.orderState(), "UNDELIVERABLE:COD_NOT_COLLECTED:CUSTOMER:"+itoa(float64(net)))
	want(t, x.r.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil), http.StatusOK, "null")
	want(t, x.r.Do(http.MethodGet, "/api/v1/rider/history", nil), http.StatusOK, `"status":"FAILED"`, `"codCollected":null`)
	want(t, x.cu.c.Do(http.MethodGet, "/api/v1/orders/"+x.order, nil), http.StatusOK, `"status":"UNDELIVERABLE"`)
	eq(t, "audits", x.scalar(`SELECT string_agg(action, ',' ORDER BY occurred_at) FROM audit_logs WHERE action LIKE 'delivery.undeliverable%'`),
		"delivery.undeliverable_reject,delivery.undeliverable_confirm")
	e.runAlerts()
	eq(t, "customer alert", x.scalar(`SELECT count(*)::text FROM outbound_messages WHERE order_id = $1 AND template = 'rovo_order_cancelled'`, x.order), "1")
	eq(t, "shop alert", x.scalar(`SELECT count(*)::text FROM outbound_messages WHERE order_id = $1 AND template = 'rovo_order_cancelled_shop'`, x.order), "0")

	// The day's report: no cash from this order, and the restaurant is owed for it apart from its
	// delivered orders.
	x.a = e.adminAs("ADMIN_OPS", uuid.Nil)
	rep := x.a.Do(http.MethodGet, "/api/v1/admin/reports/daily-cash?cityId="+seed.ID("city", seed.CityCode).String(), nil)
	want(t, rep, http.StatusOK, `"delivered":0`, `"cancelled":1`, `"riders":[]`, `"compensated":1`,
		`"codCollected":{"amountPaise":0`, `"compensation":{"amountPaise":`+itoa(float64(net)), `"owed":{"amountPaise":`+itoa(float64(net)),
		`"owedToRestaurants":{"amountPaise":`+itoa(float64(net)), `"commission":{"amountPaise":0`)

	// A second failure through the customer switches cash on delivery off until ops switch it on.
	x.next()
	x.atDoor()
	want(t, x.report("COD_PAYMENT_REFUSED", "", key()), http.StatusOK)
	want(t, x.decide(x.a, "confirm", map[string]any{"faultParty": "CUSTOMER"}, key()), http.StatusOK)
	eq(t, "strikes", x.strikes(), "2:DISABLED")
	detail := x.a.Do(http.MethodGet, "/api/v1/admin/orders/"+x.order, nil)
	want(t, detail, http.StatusOK, `"customerCodOff":true`)
	cod := "/api/v1/admin/users/" + detail.JSON["customerId"].(string) + "/cod-status"
	on := map[string]any{"status": "ENABLED", "reason": "Spoke to the customer"}
	want(t, x.a.DoWith(http.MethodPost, cod, map[string]any{"status": "ENABLED", "reason": ""}, key()), http.StatusBadRequest)
	want(t, x.a.DoWith(http.MethodPost, cod, on, key()), http.StatusOK, `"status":"ENABLED"`, `"strikes":0`)
	x.next()
	away = e.adminAs("ADMIN_OPS", uuid.MustParse(e.scalar(`SELECT id::text FROM cities WHERE code = 'OTHER'`)))
	want(t, away.DoWith(http.MethodPost, cod, on, key()), http.StatusNotFound)
	want(t, e.adminAs("ADMIN_FINANCE", uuid.Nil).DoWith(http.MethodPost, cod, on, key()), http.StatusForbidden)
}

func TestUnassignBeforePickupThenReassign(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544005")
	other := e.rider(seededSaleem)
	online(t, other)
	x.assign()
	x.prepare()
	x.steps("arrived-at-restaurant")

	// The bike broke down at the restaurant: the rider goes offline and another takes over.
	want(t, x.a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+x.did+"/unassign",
		map[string]any{"reason": "Bike broke down", "riderOffline": true}, key()), http.StatusOK, `"status":"UNASSIGNED"`)
	eq(t, "rider", x.riderState(), "OFFLINE:0:0")
	want(t, step(x.r, x.did, "picked-up", nil), http.StatusNotFound)
	want(t, x.a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+x.did+"/assign",
		map[string]any{"riderId": seed.ID("rider", seededSaleem).String(), "reason": "Next nearest"}, key()), http.StatusOK)
	act := other.Do(http.MethodGet, "/api/v1/rider/deliveries/active", nil)
	want(t, act, http.StatusOK, `"status":"ASSIGNED"`)
	if strings.Contains(act.Body.String(), "AT_RESTAURANT") {
		t.Errorf("the new rider sees the last one's steps: %s", act.Body)
	}
	want(t, step(other, x.did, "arrived-at-restaurant", nil), http.StatusOK)

	// A closed restaurant: ops cancel, which frees the rider waiting there.
	want(t, x.cancel(x.a, "RESTAURANT_CANNOT_FULFIL", "RESTAURANT", "Shutters down", key()), http.StatusOK)
	eq(t, "rider", e.scalar(`SELECT state FROM rider_availability WHERE rider_id = $1`, seed.ID("rider", seededSaleem)), "AVAILABLE")
}

// race runs both at the same moment and returns their status codes.
func race(a, b func() int) (int, int) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	var x, y int
	wg.Add(2)
	go func() { defer wg.Done(); <-start; x = a() }()
	go func() { defer wg.Done(); <-start; y = b() }()
	close(start)
	wg.Wait()
	return x, y
}

// A cancel racing a rider's step has exactly one outcome, and the money follows it.
func TestCancelRaces(t *testing.T) {
	e := setup(t)
	x := e.newRun("+919876544006")
	x.a = e.adminAs("ADMIN_OPS", uuid.Nil)
	for i := range 6 {
		if i > 0 {
			x.next()
		}
		x.assign()
		x.prepare()
		before := x.riderState()
		if i%2 == 0 {
			// Cancel against the pickup. The step-up is fresh, so either order of events may win:
			// a cancel that loses the race for the row is refused, never applied to picked-up food.
			c, p := race(func() int { return x.cancel(x.a, "ADMIN_OTHER", "NONE", "Race", key()).Code },
				func() int { return step(x.r, x.did, "picked-up", nil).Code })
			state := x.scalar(`SELECT o.status || ':' || d.status FROM orders o JOIN deliveries d ON d.order_id = o.id WHERE o.id = $1`, x.order)
			switch state {
			case "CANCELLED:CANCELLED":
				if c != http.StatusOK || !slices.Contains([]int{http.StatusOK, http.StatusConflict}, p) {
					t.Fatalf("round %d: cancel %d, pickup %d", i, c, p)
				}
			case "PICKED_UP:PICKED_UP":
				if c != http.StatusConflict || p != http.StatusOK {
					t.Fatalf("round %d: cancel %d, pickup %d", i, c, p)
				}
				x.steps("arrived-at-drop")
				want(t, step(x.r, x.did, "delivered", map[string]any{"codCollected": map[string]any{"amountPaise": x.total, "currency": "INR"}}), http.StatusOK)
			default:
				t.Fatalf("round %d: %s (cancel %d, pickup %d)", i, state, c, p)
			}
			continue
		}
		x.steps("picked-up", "arrived-at-drop")
		cash := map[string]any{"codCollected": map[string]any{"amountPaise": x.total, "currency": "INR"}}
		c, d := race(func() int { return x.cancel(x.a, "ADMIN_OTHER", "NONE", "Race", key()).Code },
			func() int { return step(x.r, x.did, "delivered", cash).Code })
		state := x.scalar(`SELECT o.status || ':' || o.payment_status || ':' || d.status FROM orders o JOIN deliveries d ON d.order_id = o.id WHERE o.id = $1`, x.order)
		switch {
		case c == http.StatusOK && d == http.StatusConflict:
			eq(t, "cancelled", state, "CANCELLED:COD_NOT_COLLECTED:CANCELLED")
			eq(t, "rider", x.riderState(), "AVAILABLE:0:"+before[strings.LastIndex(before, ":")+1:])
		case d == http.StatusOK && c == http.StatusConflict:
			eq(t, "delivered", state, "DELIVERED:COD_COLLECTED:DELIVERED")
		default:
			t.Fatalf("round %d: cancel %d, delivered %d, %s", i, c, d, state)
		}
	}
	eq(t, "cash", x.scalar(`SELECT cash_in_hand_paise::text FROM rider_availability WHERE rider_id = $1`, x.rider),
		x.scalar(`SELECT coalesce(sum(cod_collected_paise), 0)::text FROM deliveries WHERE rider_id = $1 AND status = 'DELIVERED'`, x.rider))
}
