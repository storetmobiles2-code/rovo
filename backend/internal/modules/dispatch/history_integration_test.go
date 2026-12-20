//go:build integration

package dispatch_test

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

func TestRiderHistory(t *testing.T) {
	e := setup(t)
	a := e.admin()
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	ravi := seed.ID("rider", seededRavi).String()
	r := e.rider(seededRavi)
	online(t, r)

	// No finished deliveries yet.
	empty := r.Do(http.MethodGet, "/api/v1/rider/history", nil)
	want(t, empty, http.StatusOK, `"items":[]`, `"nextCursor":null`, `"todayDeliveries":0`)

	// Deliver three cash orders.
	cu := e.customer("+919876544001")
	var codes []string
	for i := 0; i < 3; i++ {
		orderID, total := e.acceptedOrder(cu, owner)
		codes = append(codes, e.scalar(`SELECT code FROM orders WHERE id = $1`, orderID))
		did := e.deliveryOf(orderID)
		want(t, a.DoWith(http.MethodPost, "/api/v1/admin/deliveries/"+did+"/assign",
			map[string]any{"riderId": ravi, "reason": "Nearest"}, key()), http.StatusOK)
		h := key()
		h.Set("If-Match", `"v2"`)
		want(t, owner.DoWith(http.MethodPost, partnerPath(orderID, "start-preparing"), nil, h), http.StatusOK)
		want(t, step(r, did, "arrived-at-restaurant", nil), http.StatusOK)
		want(t, step(r, did, "picked-up", nil), http.StatusOK)
		want(t, step(r, did, "arrived-at-drop", nil), http.StatusOK)
		want(t, step(r, did, "delivered", map[string]any{"codCollected": map[string]any{"amountPaise": total, "currency": "INR"}}), http.StatusOK)
	}
	// Spread the finish times so the order is certain.
	e.exec(`UPDATE deliveries SET delivered_at = delivered_at - make_interval(secs => 10 * rn)
		FROM (SELECT id, row_number() OVER (ORDER BY delivered_at DESC) AS rn FROM deliveries) x WHERE x.id = deliveries.id`)

	all := r.Do(http.MethodGet, "/api/v1/rider/history", nil)
	want(t, all, http.StatusOK, `"todayDeliveries":3`, `"restaurantName":"Demo Biryani House"`, `"dropPinCode":"509001"`)
	items := all.JSON["items"].([]any)
	if len(items) != 3 || items[0].(map[string]any)["orderCode"] != codes[2] {
		t.Fatalf("history = %s", all.Body)
	}
	if items[0].(map[string]any)["codCollected"] == nil {
		t.Errorf("no cash on a cash delivery: %v", items[0])
	}

	// Pages follow on from the cursor, and a broken cursor is refused.
	if c := all.JSON["nextCursor"]; c != nil {
		t.Errorf("one page should hold three: %v", c)
	}
	first := items[0].(map[string]any)
	at, err := time.Parse(time.RFC3339Nano, first["finishedAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	cur := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "_" + first["id"].(string)))
	next := r.Do(http.MethodGet, "/api/v1/rider/history?cursor="+cur, nil)
	want(t, next, http.StatusOK)
	if rest := next.JSON["items"].([]any); len(rest) != 2 || rest[0].(map[string]any)["orderCode"] != codes[1] {
		t.Errorf("after the first = %s", next.Body)
	}
	want(t, r.Do(http.MethodGet, "/api/v1/rider/history?cursor=bad", nil), http.StatusBadRequest, "INVALID_CURSOR")

	// Another rider sees none of it; the route does not exist on other hosts.
	other := e.rider(seededSaleem)
	want(t, other.Do(http.MethodGet, "/api/v1/rider/history", nil), http.StatusOK, `"items":[]`)
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/rider/history", nil), http.StatusNotFound)
	// Someone who never applied has no history.
	want(t, e.rider("+919888811999").Do(http.MethodGet, "/api/v1/rider/history", nil), http.StatusNotFound)
}
