//go:build integration

package pricing_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/pricing"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

const (
	biryani = "demo-biryani-house"   // at the centre, radius 7 km, PER_ITEM packaging
	tiffin  = "demo-tiffin-centre"   // ~3.3 km from the centre
	meals   = "demo-telangana-meals" // radius 3 km, ~3.1 km from the centre: too far
)

var (
	centre    = map[string]any{"lat": 16.7488, "lng": 78.0035}
	bhagirath = map[string]any{"lat": 16.7480, "lng": 78.0200} // ~1.76 km east: 2.3 km by road, ₹30 slab
)

type env struct {
	*apptest.Env
	t *testing.T
	c *apptest.Client
}

// setup seeds the demo city and opens every restaurant around the clock.
func setup(t *testing.T) *env {
	e := &env{Env: apptest.New(t), t: t}
	e.Seed()
	e.c = e.Client(apptest.CustomerHost)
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

func item(slug, name string) string { return seed.ID("menu_item", slug+"/"+name).String() }
func variant(slug, name, v string) string {
	return seed.ID("item_variant", slug+"/"+name+"/"+v).String()
}
func addon(slug, group, name string) string {
	return seed.ID("addon", slug+"/"+group+"/"+name).String()
}
func restaurant(slug string) string { return seed.ID("restaurant", slug).String() }

func line(menuItemID string, qty int, extra ...func(map[string]any)) map[string]any {
	l := map[string]any{"menuItemId": menuItemID, "quantity": qty}
	for _, f := range extra {
		f(l)
	}
	return l
}

func withVariant(id string) func(map[string]any) {
	return func(l map[string]any) { l["variantId"] = id }
}
func withAddons(ids ...string) func(map[string]any) {
	return func(l map[string]any) { l["addonIds"] = ids }
}

func body(slug string, where map[string]any, lines ...map[string]any) map[string]any {
	return map[string]any{"restaurantId": restaurant(slug), "location": where, "paymentMethod": "ONLINE", "lines": lines}
}

func (e *env) quote(c *apptest.Client, b map[string]any, want int) *apptest.Response {
	e.t.Helper()
	res := c.Do(http.MethodPost, "/api/v1/cart/quote", b)
	if res.Code != want {
		e.t.Fatalf("quote = %d %s, want %d", res.Code, res.Body, want)
	}
	return res
}

func code(r *apptest.Response) string { s, _ := r.JSON["code"].(string); return s }
func paise(v any) int64               { return int64(v.(map[string]any)["amountPaise"].(float64)) }

type billLine struct {
	component, label, taxType string
	amount                    int64
	included                  bool
}

func bill(t *testing.T, res *apptest.Response) ([]billLine, int64) {
	t.Helper()
	b := res.JSON["bill"].(map[string]any)
	var out []billLine
	for _, raw := range b["lines"].([]any) {
		l := raw.(map[string]any)
		bl := billLine{component: l["component"].(string), label: l["label"].(string), amount: paise(l["amount"]),
			included: l["isIncluded"].(bool)}
		if tax, ok := l["tax"].(map[string]any); ok {
			bl.taxType = tax["type"].(string)
		}
		out = append(out, bl)
	}
	return out, paise(b["payable"])
}

func amounts(lines []billLine) []string {
	var out []string
	for _, l := range lines {
		s := l.component
		if l.taxType != "" {
			s += " " + l.taxType
		}
		if l.included {
			s += " incl"
		}
		out = append(out, s+" "+itoa(l.amount))
	}
	return out
}

func itoa(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := ""
	for {
		s = string(rune('0'+v%10)) + s
		v /= 10
		if v == 0 {
			break
		}
	}
	if neg {
		s = "-" + s
	}
	return s
}

// biryaniCart is 2 × Chicken Dum Biryani (Full by default, with raita and buttermilk) and
// 1 × Half: items ₹720, packaging 3 × ₹10, GST 5% ₹37.50, delivery ₹30 incl. GST, round off.
func biryaniCart(where map[string]any) map[string]any {
	const dish = "Chicken Dum Biryani"
	return body(biryani, where,
		line(item(biryani, dish), 2, withAddons(addon(biryani, "extras", "Extra Raita"), addon(biryani, "drink", "Buttermilk"))),
		line(item(biryani, dish), 1, withVariant(variant(biryani, dish, "Half"))),
	)
}

var biryaniBill = []string{
	"ITEM_TOTAL 72000", "PACKAGING 3000", "TAX CGST 1875", "TAX SGST 1875",
	"DELIVERY_FEE 3000", "TAX CGST incl 229", "TAX SGST incl 229", "ROUND_OFF 50",
}

func TestGuestQuote(t *testing.T) {
	e := setup(t)
	before := time.Now()
	res := e.quote(e.c, biryaniCart(bhagirath), http.StatusOK)

	lines, payable := bill(t, res)
	if got := strings.Join(amounts(lines), ", "); got != strings.Join(biryaniBill, ", ") {
		t.Errorf("bill = %s\nwant %s", got, strings.Join(biryaniBill, ", "))
	}
	if payable != 81800 {
		t.Errorf("payable = %d, want 81800", payable)
	}
	if lines[0].label != "Item total" || !strings.HasPrefix(lines[4].label, "Delivery fee (2.") ||
		lines[2].label != "CGST 2.5% on food & packaging" || lines[5].label != "incl. CGST 9% on delivery" {
		t.Errorf("labels = %+v", lines)
	}
	if res.JSON["quoteId"] != nil || res.JSON["isOrderable"] != false {
		t.Errorf("guest quote: quoteId %v, isOrderable %v", res.JSON["quoteId"], res.JSON["isOrderable"])
	}
	if d := res.JSON["distanceM"].(float64); d < 2200 || d > 2400 {
		t.Errorf("distanceM = %v", d)
	}
	exp, err := time.Parse(time.RFC3339, res.JSON["expiresAt"].(string))
	if err != nil || exp.Before(before.Add(9*time.Minute)) || exp.After(time.Now().Add(11*time.Minute)) {
		t.Errorf("expiresAt = %v (%v)", res.JSON["expiresAt"], err)
	}
	eta := res.JSON["eta"].(map[string]any)
	if eta["minMinutes"].(float64) < 25 || eta["maxMinutes"].(float64) <= eta["minMinutes"].(float64) {
		t.Errorf("eta = %v", eta)
	}
	qls := res.JSON["lines"].([]any)
	l1, l2 := qls[0].(map[string]any), qls[1].(map[string]any)
	if l1["name"] != "Chicken Dum Biryani" || l1["variantName"] != "Full" || paise(l1["unitPrice"]) != 28500 ||
		paise(l1["lineTotal"]) != 57000 || len(l1["addons"].([]any)) != 2 || l2["variantName"] != "Half" {
		t.Errorf("lines = %v", qls)
	}
	if issues := res.JSON["issues"].([]any); len(issues) != 0 {
		t.Errorf("issues = %v", issues)
	}
	// A guest is quoted COD as a first order: ₹818 is over the ₹600 first-order cap.
	opts := res.JSON["paymentOptions"].([]any)
	cod := opts[1].(map[string]any)
	if opts[0].(map[string]any)["available"] != true || cod["available"] != false || cod["reasonCode"] != "COD_LIMIT_EXCEEDED" {
		t.Errorf("payment options = %v", opts)
	}

	// Telugu labels and names; amounts are the same.
	te := e.c.DoWith(http.MethodPost, "/api/v1/cart/quote", biryaniCart(bhagirath), http.Header{"Accept-Language": {"te-IN"}})
	tl, tp := bill(t, te)
	if te.Code != http.StatusOK || tp != payable || tl[0].label != "ఐటమ్‌ల మొత్తం" ||
		te.JSON["lines"].([]any)[0].(map[string]any)["name"] != "చికెన్ దమ్ బిర్యానీ" {
		t.Errorf("te quote = %d %v", te.Code, tl)
	}

	// The same cart at the restaurant's door is in the ₹20 slab.
	near := e.quote(e.c, biryaniCart(centre), http.StatusOK)
	if nl, _ := bill(t, near); nl[4].amount != 2000 {
		t.Errorf("delivery at the door = %d, want 2000", nl[4].amount)
	}

	// The tiffin centre, ~3.3 km away (road ~4.3 km), is in the ₹40 slab; ₹45 of vada pays the small-cart fee.
	small := e.quote(e.c, body(tiffin, centre, line(item(tiffin, "Medu Vada"), 1)), http.StatusOK)
	sl, _ := bill(t, small)
	var fee, scf int64
	for _, l := range sl {
		switch l.component {
		case "DELIVERY_FEE":
			fee = l.amount
		case "SMALL_CART_FEE":
			scf = l.amount
		case "PLATFORM_FEE":
			t.Errorf("zero platform fee line shown")
		}
	}
	issues := small.JSON["issues"].([]any)
	if fee != 4000 || scf != 1500 || len(issues) != 1 {
		t.Fatalf("tiffin bill = %v issues %v", sl, issues)
	}
	is := issues[0].(map[string]any)
	if is["code"] != "SMALL_CART_FEE_APPLIES" || is["blocking"] != false || is["message"] != "Add ₹104 more to avoid the ₹15 small cart fee." {
		t.Errorf("small cart issue = %v", is)
	}
}

func TestQuoteRejects(t *testing.T) {
	e := setup(t)
	dish := item(biryani, "Chicken 65")
	cases := []struct {
		name   string
		body   map[string]any
		status int
		code   string
	}{
		{"too far", body(meals, centre, line(item(meals, "Veg Meals"), 1)), 422, "TOO_FAR"},
		{"outside", body(biryani, map[string]any{"lat": 17.4, "lng": 78.5}, line(dish, 1)), 422, "OUTSIDE_SERVICE_AREA"},
		{"empty", body(biryani, centre), 422, "CART_EMPTY"},
		{"foreign item", body(biryani, centre, line(item(tiffin, "Medu Vada"), 1)), 400, "VALIDATION_FAILED"},
		{"unknown restaurant", map[string]any{"restaurantId": uuid.NewString(), "location": centre, "paymentMethod": "ONLINE",
			"lines": []any{line(dish, 1)}}, 404, "NOT_FOUND"},
		{"qty", body(biryani, centre, line(dish, 21)), 400, "VALIDATION_FAILED"},
		{"no place", map[string]any{"restaurantId": restaurant(biryani), "paymentMethod": "ONLINE", "lines": []any{line(dish, 1)}},
			400, "VALIDATION_FAILED"},
	}
	for _, c := range cases {
		res := e.c.Do(http.MethodPost, "/api/v1/cart/quote", c.body)
		if res.Code != c.status || code(res) != c.code {
			t.Errorf("%s = %d %s, want %d %s", c.name, res.Code, res.Body, c.status, c.code)
		}
	}

	// Signed-out callers cannot use a saved address.
	anon := body(biryani, nil, line(dish, 1))
	delete(anon, "location")
	anon["addressId"] = uuid.NewString()
	if res := e.c.Do(http.MethodPost, "/api/v1/cart/quote", anon); res.Code != http.StatusUnauthorized {
		t.Errorf("anonymous addressId = %d %s", res.Code, res.Body)
	}
	// The cart lives on the customer host only.
	if res := e.Client(apptest.RestaurantHost).Do(http.MethodPost, "/api/v1/cart/quote", body(biryani, centre, line(dish, 1))); res.Code != http.StatusNotFound {
		t.Errorf("restaurant host = %d", res.Code)
	}

	e.exec(`UPDATE restaurants SET accepting_orders = false WHERE id = $1`, restaurant(biryani))
	if res := e.c.Do(http.MethodPost, "/api/v1/cart/quote", body(biryani, centre, line(dish, 1))); res.Code != 422 || code(res) != "RESTAURANT_PAUSED" {
		t.Errorf("paused = %d %s", res.Code, res.Body)
	}
	e.exec(`UPDATE restaurants SET accepting_orders = true WHERE id = $1`, restaurant(biryani))
	e.exec(`DELETE FROM restaurant_operating_hours WHERE restaurant_id = $1`, restaurant(biryani))
	if res := e.c.Do(http.MethodPost, "/api/v1/cart/quote", body(biryani, centre, line(dish, 1))); res.Code != 422 || code(res) != "RESTAURANT_CLOSED" {
		t.Errorf("closed = %d %s", res.Code, res.Body)
	}
}

func TestQuoteLineIssues(t *testing.T) {
	e := setup(t)
	e.exec(`UPDATE menu_items SET is_available = false WHERE id = $1`, item(biryani, "Chicken 65"))
	res := e.quote(e.c, body(biryani, centre,
		line(item(biryani, "Chicken 65"), 1),
		line(item(biryani, "Chicken Dum Biryani"), 1, withAddons(addon(biryani, "drink", "Buttermilk"), addon(biryani, "drink", "Sweet Lassi"))),
		line(item(biryani, "Double ka Meetha"), 2),
	), http.StatusOK)
	issues := res.JSON["issues"].([]any)
	if len(issues) != 2 {
		t.Fatalf("issues = %v", issues)
	}
	for i, want := range []string{"ITEM_UNAVAILABLE", "ADDON_SELECTION_INVALID"} {
		is := issues[i].(map[string]any)
		if is["code"] != want || is["blocking"] != true || is["lineNo"].(float64) != float64(i+1) {
			t.Errorf("issue %d = %v, want %s", i, is, want)
		}
	}
	if res.JSON["lines"].([]any)[0].(map[string]any)["available"] != false {
		t.Errorf("unavailable line not marked")
	}
	// Only the meetha is billed: 2 × ₹80 and 2 × ₹5 packaging.
	lines, _ := bill(t, res)
	if lines[0].amount != 16000 || lines[1].amount != 1000 {
		t.Errorf("bill = %v", amounts(lines))
	}

	// The tiffin centre's dosas need a roast chosen (min 1).
	dosa := e.quote(e.c, body(tiffin, centre, line(item(tiffin, "Masala Dosa"), 3)), http.StatusOK)
	if is := dosa.JSON["issues"].([]any); len(is) != 1 || is[0].(map[string]any)["code"] != "ADDON_SELECTION_INVALID" {
		t.Errorf("dosa issues = %v", is)
	}
	ok := e.quote(e.c, body(tiffin, centre, line(item(tiffin, "Masala Dosa"), 3,
		withAddons(addon(tiffin, "dosa-style", "Ghee Roast")))), http.StatusOK)
	if is := ok.JSON["issues"].([]any); len(is) != 0 {
		t.Errorf("dosa with roast issues = %v", is)
	}
	if l, _ := bill(t, ok); l[0].amount != 27000 {
		t.Errorf("dosa item total = %d, want 3 × (₹70 + ₹20)", l[0].amount)
	}

	// Asking for COD over the cap is a blocking issue.
	cod := biryaniCart(centre)
	cod["paymentMethod"] = "COD"
	codRes := e.quote(e.c, cod, http.StatusOK)
	if is := codRes.JSON["issues"].([]any); len(is) != 1 || is[0].(map[string]any)["code"] != "COD_LIMIT_EXCEEDED" ||
		is[0].(map[string]any)["blocking"] != true {
		t.Errorf("COD issues = %v", is)
	}

	// Coupons arrive in M2: a code is reported as not applicable, and the bill is unchanged.
	coupon := biryaniCart(bhagirath)
	coupon["couponCode"] = "WELCOME50"
	cr := e.quote(e.c, coupon, http.StatusOK)
	if c := cr.JSON["coupon"].(map[string]any); c["status"] != "NOT_APPLICABLE" {
		t.Errorf("coupon = %v", c)
	}
	if _, p := bill(t, cr); p != 81800 {
		t.Errorf("payable with coupon = %d", p)
	}
}

func (e *env) customer(phone string) (*apptest.Client, uuid.UUID) {
	e.t.Helper()
	c := e.Client(apptest.CustomerHost)
	res := c.Login(phone)
	id, err := uuid.Parse(res.JSON["user"].(map[string]any)["id"].(string))
	if err != nil {
		e.t.Fatalf("user id: %v", err)
	}
	return c, id
}

func (e *env) address(userID uuid.UUID, lat, lng float64) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	e.exec(`INSERT INTO customer_addresses (id, user_id, city_id, label, house_no, landmark, city_name, state_name, pin_code, location)
		VALUES ($1, $2, $3, 'HOME', '4-1-12', 'Near the demo temple', 'Mahabubnagar', 'Telangana', '509001',
		        ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography)`, id, userID, seed.ID("city", seed.CityCode), lng, lat)
	return id
}

func TestSignedInQuote(t *testing.T) {
	e := setup(t)
	c, user := e.customer("+919876500001")
	other, otherUser := e.customer("+919876500002")
	addr := e.address(user, 16.7480, 78.0200)
	otherAddr := e.address(otherUser, 16.7480, 78.0200)

	b := biryaniCart(nil)
	delete(b, "location")
	b["addressId"] = addr.String()
	res := e.quote(c, b, http.StatusOK)
	token, _ := res.JSON["quoteId"].(string)
	if !strings.HasPrefix(token, "q1.") || res.JSON["isOrderable"] != true {
		t.Fatalf("quote = %s", res.Body)
	}
	if _, p := bill(t, res); p != 81800 {
		t.Errorf("payable = %d", p)
	}
	var (
		total     int64
		orderable bool
		method    string
	)
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT total_paise, is_orderable, payment_method FROM quotes
		WHERE user_id = $1 AND address_id = $2`, user, addr).Scan(&total, &orderable, &method); err != nil {
		t.Fatal(err)
	}
	if total != 81800 || !orderable || method != "ONLINE" {
		t.Errorf("stored quote = %d %v %s", total, orderable, method)
	}

	svc := e.App.Deps.Service(app.ServicePricing).(pricing.Service)
	ctx := context.Background()
	sq, err := svc.StoredQuote(ctx, token, user)
	if err != nil || sq.TotalPaise != 81800 || sq.AddressID != addr || sq.RestaurantID.String() != restaurant(biryani) {
		t.Fatalf("stored quote = %+v, %v", sq, err)
	}
	notFound := func(name, tok string, u uuid.UUID) {
		var ae *apperr.Error
		if _, err := svc.StoredQuote(ctx, tok, u); !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
			t.Errorf("%s: %v, want 404", name, err)
		}
	}
	notFound("other user", token, otherUser)
	notFound("tampered", token[:len(token)-2]+"AA", user)
	notFound("garbage", "q1.nope", user)

	// Another customer's address is not found; a blocked cart is stored but not orderable.
	b["addressId"] = otherAddr.String()
	if res := c.Do(http.MethodPost, "/api/v1/cart/quote", b); res.Code != http.StatusNotFound {
		t.Errorf("other's address = %d %s", res.Code, res.Body)
	}
	cod := biryaniCart(nil)
	delete(cod, "location")
	cod["addressId"] = otherAddr.String()
	cod["paymentMethod"] = "COD"
	blocked := e.quote(other, cod, http.StatusOK)
	if blocked.JSON["isOrderable"] != false || blocked.JSON["quoteId"] == nil {
		t.Errorf("blocked quote = %s", blocked.Body)
	}

	// Ten minutes later the quote has expired.
	e.App.Deps.Clock = clock.NewFake(time.Now().Add(pricing.QuoteTTL + time.Second))
	var ae *apperr.Error
	if _, err := svc.StoredQuote(ctx, token, user); !errors.As(err, &ae) || ae.Code != apperr.CodeQuoteExpired {
		t.Errorf("expired: %v", err)
	}
	e.App.Deps.Clock = clock.Real{}
	e.exec(`UPDATE quotes SET consumed_at = now() WHERE user_id = $1`, user)
	if _, err := svc.StoredQuote(ctx, token, user); !errors.As(err, &ae) || ae.Code != apperr.CodeQuoteAlreadyUsed {
		t.Errorf("consumed: %v", err)
	}
}
