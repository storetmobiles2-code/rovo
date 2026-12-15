//go:build integration

package ordering_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

const (
	biryani      = "demo-biryani-house"
	biryaniOwner = "+919999900011"
	tiffinOwner  = "+919999900012"
	dish         = "Chicken Dum Biryani"
)

type env struct {
	*apptest.Env
	t   *testing.T
	svc ordering.Service
}

// setup seeds the demo city and opens every restaurant around the clock.
func setup(t *testing.T) *env {
	e := &env{Env: apptest.New(t), t: t}
	e.Seed()
	e.exec(`DELETE FROM restaurant_operating_hours`)
	e.exec(`INSERT INTO restaurant_operating_hours (id, restaurant_id, day_of_week, opens_at, closes_at)
		SELECT gen_random_uuid(), r.id, d, s.o::time, s.c::time FROM restaurants r, generate_series(1, 7) d,
		       (VALUES ('00:00', '12:00'), ('12:00', '00:00')) s(o, c)`)
	e.exec(`UPDATE restaurants SET accepting_orders = true, paused_until = NULL`)
	e.svc = e.App.Deps.Service(app.ServiceOrdering).(ordering.Service)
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

func restaurantID() string { return seed.ID("restaurant", biryani).String() }
func dishID() string       { return seed.ID("menu_item", biryani+"/"+dish).String() }

type customer struct {
	c    *apptest.Client
	id   uuid.UUID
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
	return customer{c: c, id: id, addr: addr}
}

// quote prices one biryani (under the ₹600 first-order COD cap) and returns the quote id.
func (e *env) quote(cu customer, method string) string {
	e.t.Helper()
	res := cu.c.Do(http.MethodPost, "/api/v1/cart/quote", map[string]any{
		"restaurantId": restaurantID(), "addressId": cu.addr.String(), "paymentMethod": method,
		"lines": []map[string]any{{"menuItemId": dishID(), "quantity": 1}},
	})
	if res.Code != http.StatusOK || res.JSON["isOrderable"] != true {
		e.t.Fatalf("quote = %d %s", res.Code, res.Body)
	}
	return res.JSON["quoteId"].(string)
}

func key() http.Header {
	h := http.Header{}
	h.Set("Idempotency-Key", uuid.NewString())
	return h
}

func (e *env) place(cu customer, quoteID string, h http.Header) *apptest.Response {
	return cu.c.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": quoteID, "customerNote": "Less spicy"}, h)
}

func (e *env) placed(cu customer) string {
	e.t.Helper()
	res := e.place(cu, e.quote(cu, "COD"), key())
	if res.Code != http.StatusCreated {
		e.t.Fatalf("place = %d %s", res.Code, res.Body)
	}
	return res.JSON["order"].(map[string]any)["id"].(string)
}

func code(r *apptest.Response) string { s, _ := r.JSON["code"].(string); return s }

func partnerPath(orderID, action string) string {
	p := "/api/v1/partner/restaurants/" + restaurantID() + "/orders"
	if orderID != "" {
		p += "/" + orderID
	}
	if action != "" {
		p += "/" + action
	}
	return p
}

func TestPlaceAcceptReady(t *testing.T) {
	e := setup(t)
	cu := e.customer("+919876511001")
	q := e.quote(cu, "COD")

	h := key()
	res := e.place(cu, q, h)
	if res.Code != http.StatusCreated {
		t.Fatalf("place = %d %s", res.Code, res.Body)
	}
	o := res.JSON["order"].(map[string]any)
	id := o["id"].(string)
	if o["status"] != "PLACED" || o["paymentStatus"] != "COD_DUE" || o["paymentMethod"] != "COD" ||
		len(o["items"].([]any)) != 1 || o["cancellable"].(map[string]any)["allowed"] != true {
		t.Errorf("order = %s", res.Body)
	}
	if res.Header().Get("Location") != "/api/v1/orders/"+id || res.JSON["payment"] != nil {
		t.Errorf("headers %v body %s", res.Header(), res.Body)
	}
	bill := o["bill"].(map[string]any)
	total := o["total"].(map[string]any)["amountPaise"]
	if bill["payable"].(map[string]any)["amountPaise"] != total || len(bill["lines"].([]any)) < 2 {
		t.Errorf("bill = %v", bill)
	}

	// The same key replays; a new key on the used quote is refused.
	again := e.place(cu, q, h)
	if again.Code != http.StatusCreated || again.Header().Get("Idempotent-Replayed") != "true" ||
		again.JSON["order"].(map[string]any)["id"] != id {
		t.Errorf("replay = %d %s", again.Code, again.Body)
	}
	if used := e.place(cu, q, key()); used.Code != http.StatusConflict || code(used) != "QUOTE_ALREADY_USED" {
		t.Errorf("reuse = %d %s", used.Code, used.Body)
	}
	if n := e.scalar(`SELECT count(*)::text FROM orders WHERE customer_id = $1`, cu.id); n != "1" {
		t.Errorf("orders = %s", n)
	}
	if n := e.scalar(`SELECT count(*)::text FROM river_job WHERE kind = 'ordering.accept_ladder'`); n != "1" {
		t.Errorf("accept timers = %s", n)
	}

	// The customer sees it; another customer does not.
	if g := cu.c.Do(http.MethodGet, "/api/v1/orders/"+id, nil); g.Code != http.StatusOK || g.JSON["code"] != o["code"] {
		t.Errorf("get = %d %s", g.Code, g.Body)
	}
	other := e.customer("+919876511002")
	if g := other.c.Do(http.MethodGet, "/api/v1/orders/"+id, nil); g.Code != http.StatusNotFound {
		t.Errorf("other's get = %d", g.Code)
	}
	if l := cu.c.Do(http.MethodGet, "/api/v1/orders?status=ACTIVE", nil); l.Code != http.StatusOK || len(l.JSON["items"].([]any)) != 1 {
		t.Errorf("list = %d %s", l.Code, l.Body)
	}
	if l := cu.c.Do(http.MethodGet, "/api/v1/orders?status=PAST", nil); len(l.JSON["items"].([]any)) != 0 {
		t.Errorf("past = %s", l.Body)
	}

	// The outlet sees it in its NEW tab with the customer's first name only; another outlet's
	// owner cannot reach it.
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	inbox := owner.Do(http.MethodGet, partnerPath("", "")+"?view=NEW", nil)
	if inbox.Code != http.StatusOK || len(inbox.JSON["items"].([]any)) != 1 {
		t.Fatalf("inbox = %d %s", inbox.Code, inbox.Body)
	}
	po := inbox.JSON["items"].([]any)[0].(map[string]any)
	if po["customerFirstName"] != "Asha" || po["acceptBy"] == nil || po["customerNote"] != "Less spicy" {
		t.Errorf("partner order = %v", po)
	}
	stranger := e.Client(apptest.RestaurantHost)
	stranger.Login(tiffinOwner)
	if g := stranger.Do(http.MethodGet, partnerPath(id, ""), nil); g.Code != http.StatusNotFound {
		t.Errorf("stranger = %d", g.Code)
	}
	if a := owner.Do(http.MethodPost, partnerPath(id, "ack"), nil); a.Code != http.StatusNoContent {
		t.Errorf("ack = %d %s", a.Code, a.Body)
	}

	// Accept: prep time is checked, If-Match is honoured, and a retried key is a no-op.
	if a := owner.DoWith(http.MethodPost, partnerPath(id, "accept"), map[string]any{"prepTimeMinutes": 3}, key()); a.Code != http.StatusBadRequest && a.Code != http.StatusUnprocessableEntity {
		t.Errorf("prep 3 = %d %s", a.Code, a.Body)
	}
	stale := key()
	stale.Set("If-Match", `"v9"`)
	if a := owner.DoWith(http.MethodPost, partnerPath(id, "accept"), map[string]any{"prepTimeMinutes": 20}, stale); a.Code != http.StatusPreconditionFailed {
		t.Errorf("stale = %d %s", a.Code, a.Body)
	}
	ak := key()
	ak.Set("If-Match", `"v1"`)
	acc := owner.DoWith(http.MethodPost, partnerPath(id, "accept"), map[string]any{"prepTimeMinutes": 20}, ak)
	if acc.Code != http.StatusOK || acc.JSON["status"] != "ACCEPTED" || acc.JSON["version"] != float64(2) ||
		acc.JSON["readyBy"] == nil || acc.Header().Get("ETag") != `"v2"` {
		t.Fatalf("accept = %d %s", acc.Code, acc.Body)
	}
	ak.Del("If-Match")
	if a := owner.DoWith(http.MethodPost, partnerPath(id, "accept"), map[string]any{"prepTimeMinutes": 20}, ak); a.Code != http.StatusOK || a.JSON["version"] != float64(2) {
		t.Errorf("retried accept = %d %s", a.Code, a.Body)
	}
	if a := owner.DoWith(http.MethodPost, partnerPath(id, "accept"), map[string]any{"prepTimeMinutes": 20}, key()); a.Code != http.StatusConflict || code(a) != "ORDER_INVALID_TRANSITION" {
		t.Errorf("second accept = %d %s", a.Code, a.Body)
	}
	if n := e.scalar(`SELECT count(*)::text FROM river_job WHERE kind = 'ordering.auto_preparing'`); n != "1" {
		t.Errorf("auto-preparing timers = %s", n)
	}

	// Ready straight from ACCEPTED writes the implicit PREPARING step.
	ready := owner.DoWith(http.MethodPost, partnerPath(id, "ready"), nil, key())
	if ready.Code != http.StatusOK || ready.JSON["status"] != "READY_FOR_PICKUP" {
		t.Fatalf("ready = %d %s", ready.Code, ready.Body)
	}
	if l := owner.Do(http.MethodGet, partnerPath("", "")+"?view=READY", nil); len(l.JSON["items"].([]any)) != 1 {
		t.Errorf("ready tab = %s", l.Body)
	}

	g := cu.c.Do(http.MethodGet, "/api/v1/orders/"+id, nil)
	tl := g.JSON["timeline"].([]any)
	want := []string{"PLACED", "ACCEPTED", "PREPARING", "READY_FOR_PICKUP"}
	if len(tl) != len(want) {
		t.Fatalf("timeline = %v", tl)
	}
	for i, w := range want {
		if tl[i].(map[string]any)["status"] != w {
			t.Errorf("timeline[%d] = %v, want %s", i, tl[i], w)
		}
	}
	if g.JSON["cancellable"].(map[string]any)["allowed"] != false {
		t.Errorf("ready order cancellable = %v", g.JSON["cancellable"])
	}
	if c := cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+id+"/cancel", map[string]any{"reasonCode": "CUSTOMER_CHANGED_MIND"}, key()); c.Code != http.StatusConflict || code(c) != "ORDER_NOT_CANCELLABLE" {
		t.Errorf("cancel ready = %d %s", c.Code, c.Body)
	}
}

func TestPlaceRefusals(t *testing.T) {
	e := setup(t)
	cu := e.customer("+919876511003")

	// Online payment is not offered yet.
	if res := e.place(cu, e.quote(cu, "ONLINE"), key()); res.Code != http.StatusUnprocessableEntity || code(res) != "FEATURE_DISABLED" {
		t.Errorf("online = %d %s", res.Code, res.Body)
	}
	if res := cu.c.Do(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": "x"}); res.Code != http.StatusBadRequest {
		t.Errorf("no key = %d %s", res.Code, res.Body)
	}
	// A price change since the quote answers QUOTE_CHANGED with a fresh quote that can be ordered.
	q := e.quote(cu, "COD")
	e.exec(`UPDATE menu_items SET price_paise = price_paise + 1000 WHERE id = $1`, dishID())
	e.exec(`UPDATE item_variants SET price_paise = price_paise + 1000 WHERE menu_item_id = $1`, dishID())
	h := key()
	res := e.place(cu, q, h)
	if res.Code != http.StatusConflict || code(res) != "QUOTE_CHANGED" {
		t.Fatalf("changed = %d %s", res.Code, res.Body)
	}
	fresh, _ := res.JSON["quote"].(map[string]any)["quoteId"].(string)
	if fresh == "" || fresh == q {
		t.Fatalf("fresh quote = %s", res.Body)
	}
	// The refused key is released, so the same key can carry the retry.
	if ok := e.place(cu, fresh, h); ok.Code != http.StatusCreated {
		t.Errorf("retry = %d %s", ok.Code, ok.Body)
	}
	// Other hosts do not serve the customer routes.
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	if res := owner.Do(http.MethodGet, "/api/v1/orders", nil); res.Code != http.StatusNotFound {
		t.Errorf("orders on the restaurant host = %d", res.Code)
	}
}

func TestCancelRejectAndTimers(t *testing.T) {
	e := setup(t)
	cu := e.customer("+919876511004")
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	ctx := context.Background()

	// Free cancel while PLACED; the outlet can no longer accept it.
	a := e.placed(cu)
	if c := cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+a+"/cancel", map[string]any{"reasonCode": "NOPE"}, key()); c.Code != http.StatusUnprocessableEntity || code(c) != "REASON_CODE_INVALID" {
		t.Errorf("bad reason = %d %s", c.Code, c.Body)
	}
	c := cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+a+"/cancel", map[string]any{"reasonCode": "CUSTOMER_CHANGED_MIND"}, key())
	if c.Code != http.StatusOK || c.JSON["status"] != "CANCELLED" || c.JSON["cancelReasonCode"] != "CUSTOMER_CHANGED_MIND" {
		t.Fatalf("cancel = %d %s", c.Code, c.Body)
	}
	if r := owner.DoWith(http.MethodPost, partnerPath(a, "accept"), map[string]any{"prepTimeMinutes": 15}, key()); r.Code != http.StatusConflict {
		t.Errorf("accept cancelled = %d %s", r.Code, r.Body)
	}

	// After acceptance the customer may cancel only within 60 s of placement; the 60 s timer
	// moves the order to PREPARING.
	b := e.placed(cu)
	if r := owner.DoWith(http.MethodPost, partnerPath(b, "accept"), map[string]any{"prepTimeMinutes": 15}, key()); r.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", r.Code, r.Body)
	}
	later := clock.NewFake(time.Now().Add(61 * time.Second))
	e.App.Deps.Clock = later
	if c := cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+b+"/cancel", map[string]any{"reasonCode": "CUSTOMER_OTHER"}, key()); c.Code != http.StatusConflict || code(c) != "CANCEL_GRACE_EXPIRED" {
		t.Errorf("late cancel = %d %s", c.Code, c.Body)
	}
	if err := e.svc.AutoPrepare(ctx, uuid.MustParse(b)); err != nil {
		t.Fatal(err)
	}
	if s := e.scalar(`SELECT status FROM orders WHERE id = $1`, b); s != "PREPARING" {
		t.Errorf("auto-prepared = %s", s)
	}
	if err := e.svc.AutoPrepare(ctx, uuid.MustParse(b)); err != nil { // a second run is a no-op
		t.Fatal(err)
	}
	e.App.Deps.Clock = clock.Real{}

	// Reject for items out of stock switches them off.
	d := e.placed(cu)
	if r := owner.DoWith(http.MethodPost, partnerPath(d, "reject"), map[string]any{"reasonCode": "ITEMS_OUT_OF_STOCK"}, key()); r.Code != http.StatusBadRequest && r.Code != http.StatusUnprocessableEntity {
		t.Errorf("no items = %d %s", r.Code, r.Body)
	}
	rej := owner.DoWith(http.MethodPost, partnerPath(d, "reject"),
		map[string]any{"reasonCode": "ITEMS_OUT_OF_STOCK", "outOfStockItemIds": []string{dishID()}}, key())
	if rej.Code != http.StatusOK || rej.JSON["status"] != "REJECTED" {
		t.Fatalf("reject = %d %s", rej.Code, rej.Body)
	}
	if s := e.scalar(`SELECT is_available::text FROM menu_items WHERE id = $1`, dishID()); s != "false" {
		t.Errorf("dish available = %s", s)
	}
	e.exec(`UPDATE menu_items SET is_available = true WHERE id = $1`, dishID())

	// Too busy with a pause pauses the outlet.
	f := e.placed(cu)
	busy := owner.DoWith(http.MethodPost, partnerPath(f, "reject"), map[string]any{"reasonCode": "TOO_BUSY", "pauseMinutes": 30}, key())
	if busy.Code != http.StatusOK {
		t.Fatalf("busy = %d %s", busy.Code, busy.Body)
	}
	if s := e.scalar(`SELECT pause_reason FROM restaurants WHERE id = $1`, restaurantID()); s != "TOO_MANY_ORDERS" {
		t.Errorf("pause reason = %s", s)
	}
	e.exec(`UPDATE restaurants SET paused_until = NULL, pause_reason = NULL WHERE id = $1`, restaurantID())

	// An order not accepted in 180 s is cancelled by the system and the outlet is paused.
	g := e.placed(cu)
	if err := e.svc.AcceptTimeout(ctx, uuid.MustParse(g)); err != nil { // too early: no-op
		t.Fatal(err)
	}
	if s := e.scalar(`SELECT status FROM orders WHERE id = $1`, g); s != "PLACED" {
		t.Errorf("early timeout = %s", s)
	}
	e.App.Deps.Clock = clock.NewFake(time.Now().Add(181 * time.Second))
	if err := e.svc.AcceptTimeout(ctx, uuid.MustParse(g)); err != nil {
		t.Fatal(err)
	}
	e.App.Deps.Clock = clock.Real{}
	if s := e.scalar(`SELECT status || ' ' || cancel_reason_code || ' ' || cancelled_by_role FROM orders WHERE id = $1`, g); s != "CANCELLED RESTAURANT_UNRESPONSIVE SYSTEM" {
		t.Errorf("timed out = %s", s)
	}
	if s := e.scalar(`SELECT consecutive_missed_orders::text || ' ' || (paused_until IS NOT NULL)::text FROM restaurants WHERE id = $1`, restaurantID()); s != "1 true" {
		t.Errorf("outlet after miss = %s", s)
	}
	if l := owner.Do(http.MethodGet, partnerPath("", "")+"?view=HISTORY", nil); len(l.JSON["items"].([]any)) != 4 {
		t.Errorf("history = %s", l.Body)
	}
}
