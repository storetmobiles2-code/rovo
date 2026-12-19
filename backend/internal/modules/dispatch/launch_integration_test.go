//go:build integration

package dispatch_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/notifications"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

// runAlerts works the queued order-alert jobs and then the sends they queue, as the worker would.
func (e *env) runAlerts() {
	e.t.Helper()
	ctx := context.Background()
	svc := e.App.Deps.Service(app.ServiceNotifications).(notifications.Service)
	rows, err := e.DB.Pool.Query(ctx, `SELECT args FROM river_job WHERE kind = 'notifications.order_alert' ORDER BY id`)
	if err != nil {
		e.t.Fatal(err)
	}
	var alerts []notifications.OrderAlertArgs
	for rows.Next() {
		var raw []byte
		var a notifications.OrderAlertArgs
		if err := rows.Scan(&raw); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			e.t.Fatal(err)
		}
		alerts = append(alerts, a)
	}
	rows.Close()
	for _, a := range alerts {
		// Twice: a redelivered job must not queue the messages again.
		for range 2 {
			if err := svc.OrderAlert(ctx, a); err != nil {
				e.t.Fatalf("order alert %s: %v", a.EventType, err)
			}
		}
	}
	rows, err = e.DB.Pool.Query(ctx, `SELECT args->>'messageId' FROM river_job WHERE kind = 'notifications.send_whatsapp'`)
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := svc.SendWhatsApp(ctx, id, 1, 5); err != nil {
			e.t.Fatalf("send %s: %v", id, err)
		}
	}
}

func TestWhatsAppAlertsBoardAndCashReport(t *testing.T) {
	e := setup(t)

	// Login codes go out by WhatsApp and the challenge says so.
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	if ch := e.scalar(`SELECT channel FROM otp_challenges WHERE phone_e164 = $1 ORDER BY created_at DESC LIMIT 1`, biryaniOwner); ch != "WHATSAPP" {
		t.Errorf("otp channel = %s", ch)
	}
	req := e.Client(apptest.CustomerHost).Do(http.MethodPost, "/api/v1/auth/otp/request",
		map[string]any{"phone": "+919876533009", "channel": "WHATSAPP"})
	want(t, req, http.StatusAccepted, `"channel":"WHATSAPP"`)
	if m, ok := e.App.Outbox.Latest("WHATSAPP", "+919876533009"); !ok || m.Body != "rovo_login_code" || len(m.Meta["p1"]) != 6 {
		t.Errorf("login code message = %+v %v", m, ok)
	}

	// A cash order goes from placed to delivered.
	a := e.admin()
	ravi := seed.ID("rider", seededRavi).String()
	r := e.rider(seededRavi)
	online(t, r)
	cu := e.customer("+919876533001")
	orderID, total := e.acceptedOrder(cu, owner)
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

	// A second order is cancelled by the customer before the outlet answers.
	q := cu.c.Do(http.MethodPost, "/api/v1/cart/quote", map[string]any{
		"restaurantId": restaurantID(), "addressId": cu.addr.String(), "paymentMethod": "COD",
		"lines": []map[string]any{{"menuItemId": seed.ID("menu_item", biryani+"/"+dish).String(), "quantity": 2}},
	})
	want(t, q, http.StatusOK)
	placed := cu.c.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": q.JSON["quoteId"]}, key())
	want(t, placed, http.StatusCreated)
	cancelID := placed.JSON["order"].(map[string]any)["id"].(string)
	want(t, cu.c.DoWith(http.MethodPost, "/api/v1/orders/"+cancelID+"/cancel", map[string]any{"reasonCode": "CUSTOMER_CHANGED_MIND"}, key()), http.StatusOK)

	// Each event becomes its messages once; the restaurant hears of new and cancelled orders, the
	// customer of the rest, and nobody is told what they did themselves.
	e.runAlerts()
	got := map[string]string{}
	rows, err := e.DB.Pool.Query(context.Background(), `SELECT template, recipient_type || ':' || status || ':' || to_e164
		FROM outbound_messages ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for rows.Next() {
		var tpl, v string
		if err := rows.Scan(&tpl, &v); err != nil {
			t.Fatal(err)
		}
		got[tpl] += v + " "
		n++
	}
	rows.Close()
	for tpl, wantSub := range map[string]string{
		notifications.TemplateNewOrder:           "RESTAURANT:SENT",
		notifications.TemplateOrderAccepted:      "CUSTOMER:SENT:+919876533001",
		notifications.TemplateOnTheWayCOD:        "CUSTOMER:SENT",
		notifications.TemplateDelivered:          "CUSTOMER:SENT",
		notifications.TemplateOrderCancelledShop: "RESTAURANT:SENT",
	} {
		if !strings.Contains(got[tpl], wantSub) {
			t.Errorf("%s = %q, want %q", tpl, got[tpl], wantSub)
		}
	}
	if got[notifications.TemplateCancelled] != "" {
		t.Errorf("customer told of their own cancel: %q", got[notifications.TemplateCancelled])
	}
	if n != 6 { // two new orders, accepted, on the way, delivered, cancelled to the shop
		t.Errorf("messages = %d: %v", n, got)
	}
	if m, ok := e.App.Outbox.Latest("WHATSAPP", "+919876533001"); !ok || m.Body != notifications.TemplateDelivered || m.Meta["p1"] != "Asha" {
		t.Errorf("last customer message = %+v", m)
	}

	// The order board shows the delivered order with its rider and alerts.
	city := seed.ID("city", seed.CityCode).String()
	want(t, a.Do(http.MethodGet, "/api/v1/admin/orders?view=LIVE", nil), http.StatusOK, `"items":[]`)
	today := a.Do(http.MethodGet, "/api/v1/admin/orders?view=TODAY&cityId="+city, nil)
	want(t, today, http.StatusOK, orderID, cancelID, `"riderName":`)
	want(t, a.Do(http.MethodGet, "/api/v1/admin/orders?view=ISSUES", nil), http.StatusOK, cancelID, `"status":"CANCELLED"`)
	detail := a.Do(http.MethodGet, "/api/v1/admin/orders/"+orderID, nil)
	want(t, detail, http.StatusOK, `"name":"`+dish+`"`, `"toStatus":"DELIVERED"`, `"template":"rovo_order_delivered"`, `"status":"SENT"`)
	if strings.Contains(detail.Body.String(), "+919876533001") {
		t.Errorf("order view shows the customer's phone")
	}
	want(t, a.Do(http.MethodGet, "/api/v1/admin/orders/"+uuid.NewString(), nil), http.StatusNotFound)
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/admin/orders", nil), http.StatusNotFound)

	// The rider hands in part of the cash; the day's report balances.
	half := float64(int64(total) / 2)
	want(t, a.DoWith(http.MethodPost, "/api/v1/admin/riders/"+ravi+"/cash-adjustments",
		map[string]any{"amount": map[string]any{"amountPaise": half, "currency": "INR"}, "direction": "DECREASE", "reason": "Cash handed in at the office"}, key()),
		http.StatusOK)
	rep := a.Do(http.MethodGet, "/api/v1/admin/reports/daily-cash?cityId="+city, nil)
	want(t, rep, http.StatusOK, `"delivered":1`, `"cancelled":1`, `"placed":2`)
	totals := rep.JSON["totals"].(map[string]any)
	paise := func(m any) float64 { return m.(map[string]any)["amountPaise"].(float64) }
	if paise(totals["codCollected"]) != total || paise(totals["handedIn"]) != half {
		t.Errorf("totals = %v", totals)
	}
	riders := rep.JSON["riders"].([]any)
	if len(riders) != 1 || paise(riders[0].(map[string]any)["cashInHand"]) != total-half {
		t.Errorf("riders = %v", riders)
	}
	rest := rep.JSON["restaurants"].([]any)[0].(map[string]any)
	if paise(rest["owed"])+paise(rest["commission"]) != paise(rest["foodValue"]) || paise(rest["owed"]) <= 0 {
		t.Errorf("restaurant = %v", rest)
	}
	if paise(totals["owedToRestaurants"]) != paise(rest["owed"]) {
		t.Errorf("owed total = %v", totals)
	}
	tomorrow := time.Now().In(mustLoc(t)).AddDate(0, 0, 1).Format(time.DateOnly)
	want(t, a.Do(http.MethodGet, "/api/v1/admin/reports/daily-cash?cityId="+city+"&date="+tomorrow, nil), http.StatusBadRequest, "OUT_OF_RANGE")
	want(t, a.Do(http.MethodGet, "/api/v1/admin/reports/daily-cash", nil), http.StatusBadRequest, "cityId")
	want(t, a.Do(http.MethodGet, "/api/v1/admin/reports/daily-cash?cityId="+city+"&date=2026-01-01", nil), http.StatusOK,
		`"delivered":0`, `"riders":[]`)
}

func mustLoc(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
