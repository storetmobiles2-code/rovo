//go:build integration

package erasure_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	erasuremod "github.com/storetmobiles2-code/rovo/backend/internal/modules/erasure"
	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

const (
	biryani      = "demo-biryani-house"
	biryaniOwner = "+919999900011"
	dish         = "Chicken Dum Biryani"
	asha         = "+919888822001"
	seededRavi   = "+919999900021"
	applicant    = "+919888822002"

	startPath  = "/api/v1/me/erasure-request/otp"
	deletePath = "/api/v1/me/erasure-request"
)

type env struct {
	*apptest.Env
	t *testing.T
}

func setup(t *testing.T) *env {
	e := &env{Env: apptest.New(t), t: t}
	e.Seed()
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
	var s *string
	if err := e.DB.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		e.t.Fatalf("query %q: %v", sql, err)
	}
	if s == nil {
		return "NULL"
	}
	return *s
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

func userID(login *apptest.Response) string {
	return login.JSON["user"].(map[string]any)["id"].(string)
}

type customer struct {
	c        *apptest.Client
	id, addr string
}

func (e *env) customer(phone string) customer {
	e.t.Helper()
	c := e.Client(apptest.CustomerHost)
	cu := customer{c: c, id: userID(c.Login(phone)), addr: uuid.NewString()}
	e.exec(`UPDATE users SET full_name = 'Asha Rani' WHERE id = $1`, cu.id)
	e.exec(`INSERT INTO customer_addresses (id, user_id, city_id, label, house_no, landmark, city_name, state_name, pin_code, location)
		VALUES ($1, $2, $3, 'HOME', '4-1-12', 'Near the demo temple', 'Mahabubnagar', 'Telangana', '509001',
		        ST_SetSRID(ST_MakePoint(78.0213, 16.7467), 4326)::geography)`, cu.addr, cu.id, seed.ID("city", seed.CityCode))
	return cu
}

func (e *env) quote(cu customer) string {
	e.t.Helper()
	q := cu.c.Do(http.MethodPost, "/api/v1/cart/quote", map[string]any{
		"restaurantId": seed.ID("restaurant", biryani).String(), "addressId": cu.addr, "paymentMethod": "COD",
		"lines": []map[string]any{{"menuItemId": seed.ID("menu_item", biryani+"/"+dish).String(), "quantity": 1, "note": "for my mother"}},
	})
	want(e.t, q, http.StatusOK)
	return q.JSON["quoteId"].(string)
}

func (e *env) placed(cu customer) string {
	e.t.Helper()
	res := cu.c.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": e.quote(cu), "customerNote": "Ring Asha",
		"deliveryInstructions": "Blue gate"}, key())
	want(e.t, res, http.StatusCreated)
	return res.JSON["order"].(map[string]any)["id"].(string)
}

func (e *env) deliver(orderID string) {
	e.t.Helper()
	e.exec(`UPDATE orders SET status = 'DELIVERED', payment_status = 'COD_COLLECTED', delivered_at = now(), closed_at = now() WHERE id = $1`, orderID)
}

// start asks for the deletion code and returns the challenge and the code.
func (e *env) start(c *apptest.Client, phone string) (string, string) {
	e.t.Helper()
	res := c.Do(http.MethodPost, startPath, nil)
	want(e.t, res, http.StatusAccepted, `"channel"`)
	return res.JSON["challengeId"].(string), e.OTP(phone)
}

func confirm(c *apptest.Client, challenge, code string) *apptest.Response {
	return c.Do(http.MethodPost, deletePath, map[string]any{"challengeId": challenge, "code": code})
}

func wrong(code string) string {
	if code[0] == '9' {
		return "0" + code[1:]
	}
	return "9" + code[1:]
}

func holds(res *apptest.Response) string {
	b, _ := json.Marshal(res.JSON["holds"])
	return string(b)
}

func (e *env) erasure() erasuremod.Service {
	return e.App.Deps.Service(platform.ServiceErasure).(erasuremod.Service)
}

func (e *env) upload(c *apptest.Client, docType string) string {
	e.t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for i := range 120 {
		img.Set(i, i%80, color.RGBA{uint8(i), 40, 90, 255})
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		e.t.Fatal(err)
	}
	init := c.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": docType, "contentType": "image/jpeg", "sizeBytes": buf.Len()})
	want(e.t, init, http.StatusOK)
	id := init.JSON["fileId"].(string)
	bucket, k := e.object(id)
	if err := e.App.Deps.Blob.Put(context.Background(), bucket, k, "", bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil {
		e.t.Fatal(err)
	}
	want(e.t, c.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusOK, `"status":"READY"`)
	return id
}

func (e *env) object(fileID string) (bucket, key string) {
	e.t.Helper()
	return e.scalar(`SELECT bucket FROM file_objects WHERE id = $1`, fileID), e.scalar(`SELECT object_key FROM file_objects WHERE id = $1`, fileID)
}

func (e *env) stored(fileID string) bool {
	e.t.Helper()
	bucket, k := e.object(fileID)
	rc, err := e.App.Deps.Blob.Get(context.Background(), bucket, k)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, rc)
	_ = rc.Close()
	return true
}

func TestCustomerDeletesAccount(t *testing.T) {
	e := setup(t)
	cu := e.customer(asha)
	orderID := e.placed(cu)
	e.exec(`UPDATE orders SET cancel_reason_text = NULL WHERE id = $1`, orderID)
	total := e.scalar(`SELECT total_paise::text FROM orders WHERE id = $1`, orderID)
	e.quote(cu)
	e.exec(`INSERT INTO outbound_messages (id, recipient_type, to_e164, template, lang, order_id, event_id)
		VALUES (gen_random_uuid(), 'CUSTOMER', $1, 'x', 'en', $2, gen_random_uuid())`, asha, orderID)
	e.exec(`INSERT INTO waitlist (id, phone_e164, location, consent_notice_version)
		VALUES (gen_random_uuid(), $1, ST_SetSRID(ST_MakePoint(78, 16.7), 4326)::geography, 'v1')`, asha)
	rating := uuid.NewString()
	e.exec(`INSERT INTO ratings (id, order_id, city_id, rater_user_id, target_type, restaurant_id, stars)
		SELECT $1, id, city_id, customer_id, 'RESTAURANT', restaurant_id, 4 FROM orders WHERE id = $2`, rating, orderID)
	e.exec(`INSERT INTO reviews (id, rating_id, restaurant_id, body) VALUES (gen_random_uuid(), $1, $2, 'Asha liked it')`,
		rating, seed.ID("restaurant", biryani))

	// Signed out: nothing to delete.
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodPost, startPath, nil), http.StatusUnauthorized)

	// A live order holds the account, before a code is sent.
	blocked := cu.c.Do(http.MethodPost, startPath, nil)
	want(t, blocked, http.StatusConflict, "ACCOUNT_DELETION_BLOCKED")
	if holds(blocked) != `["OPEN_ORDER"]` {
		t.Fatalf("holds = %s", holds(blocked))
	}
	e.deliver(orderID)

	// A second device is signed in too.
	other := e.Client(apptest.CustomerHost)
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '20 minutes'`)
	other.Login(asha)

	challenge, code := e.start(cu.c, asha)
	bad := confirm(cu.c, challenge, wrong(code))
	want(t, bad, http.StatusUnprocessableEntity, "OTP_INVALID", `"attemptsLeft":4`)
	if n := e.scalar(`SELECT attempts::text FROM otp_challenges WHERE id = $1`, challenge); n != "1" {
		t.Fatalf("a wrong code must be counted, attempts = %s", n)
	}

	done := confirm(cu.c, challenge, code)
	want(t, done, http.StatusAccepted, `"status":"COMPLETED"`, "dueAt")
	if cu.c.Cookie("rovo_at") != nil || cu.c.Cookie("rovo_rt") != nil {
		t.Error("the session cookies must be cleared")
	}
	want(t, other.Do(http.MethodGet, "/api/v1/me", nil), http.StatusNotFound)
	want(t, other.Do(http.MethodPost, "/api/v1/auth/refresh", nil), http.StatusUnauthorized)

	for sql, wantVal := range map[string]string{
		`SELECT concat_ws('|', status, phone_e164, email, full_name) FROM users WHERE id = $1`:                              "ANONYMIZED",
		`SELECT count(*)::text FROM customer_addresses WHERE user_id = $1`:                                                  "0",
		`SELECT count(*)::text FROM customer_profiles WHERE user_id = $1`:                                                   "0",
		`SELECT count(*)::text FROM sessions WHERE user_id = $1`:                                                            "0",
		`SELECT count(*)::text FROM devices WHERE user_id = $1`:                                                             "0",
		`SELECT count(*)::text FROM user_roles WHERE user_id = $1`:                                                          "0",
		`SELECT count(*)::text FROM quotes WHERE user_id = $1`:                                                              "0",
		`SELECT count(*)::text FROM idempotency_keys WHERE principal_id = $1::text`:                                         "0",
		`SELECT count(*)::text FROM ratings WHERE rater_user_id = $1`:                                                       "0",
		`SELECT count(*)::text FROM reviews WHERE $1::uuid IS NOT NULL`:                                                     "0",
		`SELECT count(*)::text FROM outbound_messages WHERE $1::uuid IS NOT NULL`:                                           "0",
		`SELECT count(*)::text FROM waitlist WHERE $1::uuid IS NOT NULL`:                                                    "0",
		`SELECT count(*)::text FROM order_items i JOIN orders o ON o.id = i.order_id WHERE customer_id = $1 AND note <> ''`: "0",
		`SELECT count(*)::text FROM audit_logs WHERE action = 'account.delete' AND actor_id = $1 AND outcome = 'SUCCESS'`:   "1",
		`SELECT count(*)::text FROM erasure_requests WHERE user_id = $1 AND status = 'COMPLETED' AND steps_completed ? 'users'
			AND due_at - created_at = interval '30 days'`: "1",
	} {
		if got := e.scalar(sql, cu.id); got != wantVal {
			t.Errorf("%s = %q, want %q", sql, got, wantVal)
		}
	}
	if n := e.scalar(`SELECT count(*)::text FROM otp_challenges WHERE phone_e164 = $1`, asha); n != "0" {
		t.Errorf("codes left = %s", n)
	}
	// The order stays as a tax record, without the person.
	if got := e.scalar(`SELECT total_paise::text FROM orders WHERE id = $1`, orderID); got != total {
		t.Errorf("total = %s, want %s", got, total)
	}
	snap := e.scalar(`SELECT delivery_address_snapshot::text || coalesce(customer_note, '') || coalesce(delivery_instructions, '') FROM orders WHERE id = $1`, orderID)
	for _, leak := range []string{"4-1-12", "temple", "Asha", "Blue gate", "78.0213", "16.7467"} {
		if strings.Contains(snap, leak) {
			t.Errorf("the order still holds %q: %s", leak, snap)
		}
	}
	if !strings.Contains(snap, "509001") {
		t.Errorf("the PIN code (place of supply) must stay: %s", snap)
	}
	if got := e.scalar(`SELECT (ST_Distance(drop_location, ST_SetSRID(ST_MakePoint(78.0213, 16.7467), 4326)::geography) > 0)::text FROM orders WHERE id = $1`, orderID); got != "true" {
		t.Error("the drop point must be moved to the locality")
	}

	// The restaurant can still open the old order.
	owner := e.Client(apptest.RestaurantHost)
	owner.Login(biryaniOwner)
	want(t, owner.Do(http.MethodGet, "/api/v1/partner/restaurants/"+seed.ID("restaurant", biryani).String()+"/orders/"+orderID, nil), http.StatusOK)

	// The same number signs up again as a new person with no history.
	again := e.Client(apptest.CustomerHost)
	res := again.Login(asha)
	if userID(res) == cu.id || res.JSON["isNewUser"] != true {
		t.Errorf("a new sign-up must be a new account: %v", res.JSON)
	}
	if list := again.Do(http.MethodGet, "/api/v1/orders", nil); strings.Contains(list.Body.String(), orderID) {
		t.Error("the new account sees the old orders")
	}
}

func TestDeletionCodeRules(t *testing.T) {
	e := setup(t)
	cu := e.customer(asha)
	mallory := e.customer("+919888822009")

	// A login code does not delete an account, and a deletion code does not sign anyone in.
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '20 minutes'`)
	login := e.Client(apptest.CustomerHost).Do(http.MethodPost, "/api/v1/auth/otp/request", map[string]any{"phone": asha, "channel": "SMS"})
	want(t, login, http.StatusAccepted)
	want(t, confirm(cu.c, login.JSON["challengeId"].(string), e.OTP(asha)), http.StatusUnprocessableEntity, "OTP_INVALID")
	challenge, code := e.start(cu.c, asha)
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodPost, "/api/v1/auth/otp/verify", map[string]any{
		"challengeId": challenge, "code": code, "deviceInstallId": "x"}), http.StatusUnprocessableEntity, "OTP_INVALID")

	// Somebody else's code, and a malformed one.
	want(t, confirm(mallory.c, challenge, code), http.StatusUnprocessableEntity, "OTP_INVALID")
	want(t, confirm(cu.c, challenge, "12"), http.StatusBadRequest, "INVALID_CODE")
	want(t, confirm(cu.c, uuid.NewString(), code), http.StatusUnprocessableEntity, "OTP_INVALID")

	// Asking again at once waits; five wrong codes end the challenge even for the right one.
	want(t, cu.c.Do(http.MethodPost, startPath, nil), http.StatusTooManyRequests, "OTP_RESEND_TOO_SOON")
	for range 4 {
		want(t, confirm(cu.c, challenge, wrong(code)), http.StatusUnprocessableEntity, "OTP_INVALID")
	}
	want(t, confirm(cu.c, challenge, wrong(code)), http.StatusUnprocessableEntity, "OTP_ATTEMPTS_EXCEEDED")
	want(t, confirm(cu.c, challenge, code), http.StatusUnprocessableEntity, "OTP_ATTEMPTS_EXCEEDED")

	// Five more wrong codes reach the hourly limit and lock the number's codes, login included.
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '20 minutes'`)
	challenge, code = e.start(cu.c, asha)
	for range 4 {
		confirm(cu.c, challenge, wrong(code))
	}
	want(t, confirm(cu.c, challenge, wrong(code)), http.StatusTooManyRequests)
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '20 minutes'`)
	want(t, cu.c.Do(http.MethodPost, startPath, nil), http.StatusTooManyRequests)
	want(t, e.Client(apptest.CustomerHost).Do(http.MethodPost, "/api/v1/auth/otp/request", map[string]any{"phone": asha, "channel": "SMS"}), http.StatusTooManyRequests)

	// An expired code.
	challenge, code = e.start(mallory.c, "+919888822009")
	e.exec(`UPDATE otp_challenges SET expires_at = now() - interval '1 second' WHERE id = $1`, challenge)
	want(t, confirm(mallory.c, challenge, code), http.StatusUnprocessableEntity, "OTP_EXPIRED")

	// A hold that appears after the code was sent does not use the code up.
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '20 minutes'`)
	challenge, code = e.start(mallory.c, "+919888822009")
	orderID := e.placed(mallory)
	want(t, confirm(mallory.c, challenge, code), http.StatusConflict, "ACCOUNT_DELETION_BLOCKED", "OPEN_ORDER")
	e.deliver(orderID)
	want(t, confirm(mallory.c, challenge, code), http.StatusAccepted)

	// Neither account was touched by the failures.
	if got := e.scalar(`SELECT status FROM users WHERE id = $1`, cu.id); got != "ACTIVE" {
		t.Errorf("status = %s", got)
	}
}

// TestDeletionRacesWithNewOrder: whichever comes first wins, and no live order is ever left
// behind on a deleted account.
func TestDeletionRacesWithNewOrder(t *testing.T) {
	e := setup(t)
	for i := range 6 {
		phone := "+9198888230" + string(rune('0'+i)) + "0"
		cu := e.customer(phone)
		quote := e.quote(cu)
		challenge, code := e.start(cu.c, phone)

		// Two clients with the same session, so the requests can run at the same time.
		second := e.Client(apptest.CustomerHost)
		for _, n := range []string{"rovo_at", "rovo_rt"} {
			if ck := cu.c.Cookie(n); ck != nil {
				second.SetCookie(n, ck.Value)
			}
		}
		var (
			wg           sync.WaitGroup
			order, erase *apptest.Response
		)
		wg.Go(func() {
			order = second.DoWith(http.MethodPost, "/api/v1/orders", map[string]any{"quoteId": quote}, key())
		})
		wg.Go(func() {
			if i%2 == 0 {
				time.Sleep(time.Duration(i) * 2 * time.Millisecond)
			}
			erase = confirm(cu.c, challenge, code)
		})
		wg.Wait()
		live := e.scalar(`SELECT count(*)::text FROM orders WHERE customer_id = $1`, cu.id)
		status := e.scalar(`SELECT status FROM users WHERE id = $1`, cu.id)
		switch {
		case order.Code == http.StatusCreated && erase.Code == http.StatusConflict && live == "1" && status == "ACTIVE":
		case order.Code >= 400 && order.Code < 500 && erase.Code == http.StatusAccepted && live == "0" && status == "ANONYMIZED":
		default:
			t.Fatalf("round %d: order %d %s, deletion %d %s, orders %s, user %s", i, order.Code, order.Body, erase.Code, erase.Body, live, status)
		}
	}
}

func TestDeletionTwiceAtOnce(t *testing.T) {
	e := setup(t)
	cu := e.customer(asha)
	challenge, code := e.start(cu.c, asha)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		c := e.Client(apptest.CustomerHost)
		c.SetCookie("rovo_at", cu.c.Cookie("rovo_at").Value)
		wg.Go(func() { codes[i] = confirm(c, challenge, code).Code })
	}
	wg.Wait()
	if codes[0]+codes[1] != http.StatusAccepted+http.StatusUnauthorized {
		t.Fatalf("statuses = %v, want one 202 and one 401", codes)
	}
	if n := e.scalar(`SELECT count(*)::text FROM erasure_requests`); n != "1" {
		t.Errorf("requests = %s", n)
	}
}

// TestNothingNewForErasedUser: a request that slipped past the sign-in check cannot write rows for
// a person who is gone.
func TestNothingNewForErasedUser(t *testing.T) {
	e := setup(t)
	cu := e.customer(asha)
	stale := e.Client(apptest.CustomerHost)
	stale.SetCookie("rovo_at", cu.c.Cookie("rovo_at").Value)
	challenge, code := e.start(cu.c, asha)
	want(t, confirm(cu.c, challenge, code), http.StatusAccepted)

	want(t, stale.Do(http.MethodPost, startPath, nil), http.StatusUnauthorized, "SESSION_REVOKED")
	res := stale.DoWith(http.MethodPost, "/api/v1/me/addresses", map[string]any{
		"label": "HOME", "houseNo": "1", "buildingStreet": "Road", "location": map[string]any{"lat": 16.7480, "lng": 78.0200}, "pinCode": "509001",
	}, key())
	if res.Code < 400 || res.Code >= 500 {
		t.Errorf("address after deletion = %d %s", res.Code, res.Body)
	}
	for _, sql := range []string{
		`INSERT INTO user_roles (id, user_id, role, granted_at) VALUES (gen_random_uuid(), $1, 'CUSTOMER', now())`,
		`INSERT INTO sessions (id, user_id, audience, idle_timeout_s, absolute_timeout_s, amr, idle_expires_at, absolute_expires_at)
			VALUES (gen_random_uuid(), $1, 'customer', 1, 1, '{otp}', now(), now())`,
		`INSERT INTO customer_profiles (user_id) VALUES ($1)`,
	} {
		if _, err := e.DB.Pool.Exec(context.Background(), sql, cu.id); err == nil || !strings.Contains(err.Error(), "is erased") {
			t.Errorf("%s: err = %v, want the erased-user refusal", sql, err)
		}
	}
}

func TestRiderDeletesAccount(t *testing.T) {
	e := setup(t)
	c := e.Client(apptest.RiderHost)
	uid := userID(c.Login(seededRavi))
	rider := e.scalar(`SELECT id::text FROM riders WHERE user_id = $1`, uid)

	// Cash first, then a delivery, then both.
	e.exec(`UPDATE rider_availability SET cash_in_hand_paise = 25000 WHERE rider_id = $1`, rider)
	res := c.Do(http.MethodPost, startPath, nil)
	want(t, res, http.StatusConflict, "ACCOUNT_DELETION_BLOCKED")
	if holds(res) != `["CASH_IN_HAND"]` {
		t.Fatalf("holds = %s", holds(res))
	}
	e.exec(`UPDATE rider_availability SET state = 'ON_DELIVERY', active_delivery_count = 1 WHERE rider_id = $1`, rider)
	if res = c.Do(http.MethodPost, startPath, nil); holds(res) != `["ACTIVE_DELIVERY","CASH_IN_HAND"]` {
		t.Fatalf("holds = %d %s", res.Code, res.Body)
	}
	e.exec(`UPDATE rider_availability SET state = 'AVAILABLE', active_delivery_count = 0, cash_in_hand_paise = 0,
		last_location = ST_SetSRID(ST_MakePoint(78, 16.7), 4326)::geography WHERE rider_id = $1`, rider)
	e.exec(`UPDATE riders SET legal_name = 'Ravi K', emergency_contact_phone = '+919876500001', approved_at = now() WHERE id = $1`, rider)
	e.exec(`INSERT INTO rider_location_pings (rider_id, recorded_at, location) VALUES ($1, now(), ST_SetSRID(ST_MakePoint(78, 16.7), 4326)::geography)`, rider)

	// One approved document, one refused, and one photo never attached to anything.
	files := map[string]string{"APPROVED": e.upload(c, "DRIVING_LICENSE"), "REJECTED": e.upload(c, "PAN_CARD"), "LOOSE": e.upload(c, "SELFIE")}
	for st, dt := range map[string]string{"APPROVED": "DRIVING_LICENSE", "REJECTED": "PAN_CARD"} {
		e.exec(`DELETE FROM rider_kyc_documents WHERE rider_id = $1 AND doc_type = $2`, rider, dt)
		e.exec(`INSERT INTO rider_kyc_documents (id, rider_id, doc_type, file_id, status) VALUES (gen_random_uuid(), $1, $2, $3, $4)`, rider, dt, files[st], st)
	}

	challenge, code := e.start(c, seededRavi)
	want(t, confirm(c, challenge, code), http.StatusAccepted, `"status":"EXECUTING"`)
	want(t, c.Do(http.MethodGet, "/api/v1/rider/me", nil), http.StatusUnauthorized)

	if got := e.scalar(`SELECT concat_ws('|', status, legal_name, emergency_contact_phone, vehicle_reg_no) FROM riders WHERE id = $1`, rider); got != "OFFBOARDED" {
		t.Errorf("rider = %s", got)
	}
	if got := e.scalar(`SELECT concat_ws('|', state, last_location::text) FROM rider_availability WHERE rider_id = $1`, rider); got != "OFFLINE" {
		t.Errorf("availability = %s", got)
	}
	if got := e.scalar(`SELECT count(*)::text FROM rider_location_pings WHERE rider_id = $1`, rider); got != "0" {
		t.Errorf("pings = %s", got)
	}
	if got := e.scalar(`SELECT string_agg(status, ',') FROM rider_kyc_documents WHERE rider_id = $1`, rider); got != "APPROVED" {
		t.Errorf("documents left = %s", got)
	}

	// The store is down at first: the request waits, and the next run finishes it.
	broken := e.App.Deps.Blob
	e.App.Deps.Blob = failingStore{broken}
	if n, err := e.erasure().PurgeFiles(context.Background()); err == nil || n != 0 {
		t.Fatalf("purge with a broken store = %d, %v", n, err)
	}
	e.App.Deps.Blob = broken
	if n, err := e.erasure().PurgeFiles(context.Background()); err != nil || n != 1 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if !e.stored(files["APPROVED"]) || e.stored(files["REJECTED"]) || e.stored(files["LOOSE"]) {
		t.Errorf("stored: approved %v, rejected %v, loose %v", e.stored(files["APPROVED"]), e.stored(files["REJECTED"]), e.stored(files["LOOSE"]))
	}
	if got := e.scalar(`SELECT status FROM erasure_requests WHERE user_id = $1`, uid); got != "COMPLETED" {
		t.Errorf("request = %s", got)
	}
}

type failingStore struct{ blob.Store }

func (failingStore) Delete(context.Context, string, string) error { return errors.New("store down") }

func TestOwnerDeletesAccount(t *testing.T) {
	e := setup(t)
	c := e.Client(apptest.RestaurantHost)
	uid := userID(c.Login(biryaniOwner))
	outlet := seed.ID("restaurant", biryani).String()

	res := c.Do(http.MethodPost, startPath, nil)
	want(t, res, http.StatusConflict, "ACCOUNT_DELETION_BLOCKED")
	if holds(res) != `["ACTIVE_OUTLET"]` {
		t.Fatalf("holds = %s", holds(res))
	}

	// Closed by ops, but an order is still on its way.
	cu := e.customer(asha)
	orderID := e.placed(cu)
	e.exec(`UPDATE restaurants SET status = 'SUSPENDED' WHERE id = $1`, outlet)
	if res = c.Do(http.MethodPost, startPath, nil); holds(res) != `["OUTLET_ORDER"]` {
		t.Fatalf("holds = %d %s", res.Code, res.Body)
	}
	e.deliver(orderID)
	e.exec(`UPDATE restaurants SET approved_at = now() WHERE id = $1`, outlet)

	challenge, code := e.start(c, biryaniOwner)
	want(t, confirm(c, challenge, code), http.StatusAccepted)
	got := e.scalar(`SELECT concat_ws('|', status, phone_e164, accepting_orders::text, (address_line <> '')::text) FROM restaurants WHERE id = $1`, outlet)
	if got != "OFFBOARDED|false|true" {
		t.Errorf("outlet = %s", got)
	}
	if n := e.scalar(`SELECT count(*)::text FROM restaurant_users WHERE user_id = $1`, uid); n != "0" {
		t.Errorf("memberships = %s", n)
	}
	// Customers no longer see it, and their old order still opens.
	want(t, cu.c.Do(http.MethodGet, "/api/v1/orders/"+orderID, nil), http.StatusOK)
}

func TestOwnerWithPartnerLeavesOutletOpen(t *testing.T) {
	e := setup(t)
	outlet := seed.ID("restaurant", biryani).String()
	e.exec(`INSERT INTO restaurant_users (id, restaurant_id, user_id, role)
		SELECT gen_random_uuid(), $1, user_id, 'RESTAURANT_OWNER' FROM restaurant_users WHERE restaurant_id <> $1 AND role = 'RESTAURANT_OWNER' LIMIT 1`, outlet)
	c := e.Client(apptest.RestaurantHost)
	c.Login(biryaniOwner)
	challenge, code := e.start(c, biryaniOwner)
	want(t, confirm(c, challenge, code), http.StatusAccepted)
	if got := e.scalar(`SELECT status || (phone_e164 IS NOT NULL)::text FROM restaurants WHERE id = $1`, outlet); got != "ACTIVEtrue" {
		t.Errorf("outlet = %s, want it to carry on with the other owner", got)
	}
}

func TestApplicantDeletesAccount(t *testing.T) {
	e := setup(t)
	c := e.Client(apptest.RestaurantHost)
	c.Login(applicant)
	res := c.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", map[string]any{
		"name": "Paradise Kitchen", "phone": applicant, "address": "12-3, Station Road", "landmark": "Bus stand",
		"location": map[string]any{"lat": 16.7488, "lng": 78.0035}, "pinCode": "509001", "cuisineCodes": []string{"BIRYANI"}, "dietType": "MIXED",
	})
	want(t, res, http.StatusCreated)
	rid := res.JSON["restaurantId"].(string)
	file := e.upload(c, "PAN_CARD")
	want(t, c.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/documents",
		map[string]any{"docType": "PAN_CARD", "fileId": file}), http.StatusCreated)

	challenge, code := e.start(c, applicant)
	want(t, confirm(c, challenge, code), http.StatusAccepted, `"status":"EXECUTING"`)
	got := e.scalar(`SELECT concat_ws('|', status, phone_e164, address_line, landmark,
		(SELECT count(*) FROM restaurant_kyc_documents WHERE restaurant_id = r.id)::text) FROM restaurants r WHERE id = $1`, rid)
	if got != "OFFBOARDED||0" {
		t.Errorf("application = %s", got)
	}
	if _, err := e.erasure().PurgeFiles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.stored(file) {
		t.Error("the document image is still stored")
	}
}

func TestBlockedAccountGoesThroughSupport(t *testing.T) {
	e := setup(t)
	cu := e.customer(asha)
	e.exec(`UPDATE users SET status = 'BLOCKED' WHERE id = $1`, cu.id)
	want(t, cu.c.Do(http.MethodPost, startPath, nil), http.StatusForbidden, "ACCOUNT_BLOCKED")
}
