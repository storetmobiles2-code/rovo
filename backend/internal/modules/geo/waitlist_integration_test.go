//go:build integration

package geo_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

const waitlistPath = "/api/v1/public/waitlist"

var hyderabad = map[string]any{"lat": 17.3850, "lng": 78.4867}

func join(c *apptest.Client, key string, body map[string]any) *apptest.Response {
	h := http.Header{}
	if key != "" {
		h.Set("Idempotency-Key", key)
	}
	return c.DoWith(http.MethodPost, waitlistPath, body, h)
}

func waiting(t *testing.T, env *apptest.Env) int {
	t.Helper()
	var n int
	if err := env.DB.Pool.QueryRow(context.Background(), `SELECT count(*) FROM waitlist WHERE status = 'WAITING'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWaitlist(t *testing.T) {
	env := apptest.New(t)
	seeded := env.Seed()
	guest := env.Client(apptest.CustomerHost)
	body := map[string]any{"location": hyderabad, "phone": "+919876500201", "pinCode": "500001", "noticeVersion": "waitlist-2026-12"}

	res := join(guest, "0193f000-0000-7000-8000-000000000001", body)
	if res.Code != http.StatusCreated || res.JSON["status"] != "WAITING" {
		t.Fatalf("join = %d %s", res.Code, res.Body)
	}
	// A retry with the same key replays; the same person nearby with a new key adds nothing.
	res = join(guest, "0193f000-0000-7000-8000-000000000001", body)
	if res.Code != http.StatusCreated || res.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("replay = %d %v", res.Code, res.Header())
	}
	if res := join(guest, "0193f000-0000-7000-8000-000000000002", body); res.Code != http.StatusCreated {
		t.Errorf("repeat = %d %s", res.Code, res.Body)
	}
	if n := waiting(t, env); n != 1 {
		t.Errorf("waiting rows = %d, want 1", n)
	}
	// The same key with another body is refused.
	other := map[string]any{"location": hyderabad, "phone": "+919876500202", "noticeVersion": "waitlist-2026-12"}
	if res := join(guest, "0193f000-0000-7000-8000-000000000001", other); res.Code != http.StatusUnprocessableEntity {
		t.Errorf("key reuse = %d %s", res.Code, res.Body)
	}

	if res := join(guest, "", body); res.Code != http.StatusBadRequest || res.JSON["code"] != "IDEMPOTENCY_KEY_REQUIRED" {
		t.Errorf("no key = %d %s", res.Code, res.Body)
	}
	// A guest must give a phone, and agree to the notice.
	res = join(guest, "0193f000-0000-7000-8000-000000000003", map[string]any{"location": hyderabad, "noticeVersion": " "})
	if res.Code != http.StatusBadRequest {
		t.Errorf("no phone = %d %s", res.Code, res.Body)
	}
	// A refused request frees its key for the corrected retry.
	res = join(guest, "0193f000-0000-7000-8000-000000000003", map[string]any{"location": hyderabad, "phone": "+919876500203", "noticeVersion": "waitlist-2026-12"})
	if res.Code != http.StatusCreated {
		t.Errorf("corrected retry = %d %s", res.Code, res.Body)
	}
	if res := join(guest, "0193f000-0000-7000-8000-000000000004", map[string]any{"location": hyderabad, "phone": "98765", "noticeVersion": "v1"}); res.Code != http.StatusBadRequest {
		t.Errorf("bad phone = %d", res.Code)
	}

	// A signed-in member needs no phone. A pin in a city that is not live yet is kept against it.
	exec(t, env, `UPDATE cities SET status = 'PLANNED'`)
	member := env.Client(apptest.CustomerHost)
	member.Login("+919876500204")
	res = join(member, "0193f000-0000-7000-8000-000000000005", map[string]any{
		"location": map[string]any{"lat": 16.7488, "lng": 78.0035}, "noticeVersion": "waitlist-2026-12"})
	if res.Code != http.StatusCreated {
		t.Fatalf("member = %d %s", res.Code, res.Body)
	}
	var withCity int
	if err := env.DB.Pool.QueryRow(context.Background(), `SELECT count(*) FROM waitlist WHERE city_id = $1 AND user_id IS NOT NULL
		AND phone_e164 IS NULL AND consent_notice_version = 'waitlist-2026-12'`, seeded.CityID).Scan(&withCity); err != nil {
		t.Fatal(err)
	}
	if withCity != 1 {
		t.Errorf("member row with city = %d", withCity)
	}

	if res := join(env.Client(apptest.RestaurantHost), "0193f000-0000-7000-8000-000000000006", body); res.Code != http.StatusNotFound {
		t.Errorf("restaurant host = %d", res.Code)
	}
}

func TestWaitlistRateLimit(t *testing.T) {
	env := apptest.New(t)
	env.Seed()
	guest := env.Client(apptest.CustomerHost)
	var last *apptest.Response
	for i := 0; i < 21; i++ {
		last = join(guest, fmt.Sprintf("0193f000-0000-7000-8000-%012d", 100+i), map[string]any{
			"location": hyderabad, "phone": fmt.Sprintf("+9198765003%02d", i), "noticeVersion": "v1"})
		if i < 20 && last.Code != http.StatusCreated {
			t.Fatalf("sign-up %d = %d %s", i+1, last.Code, last.Body)
		}
	}
	if last.Code != http.StatusTooManyRequests {
		t.Errorf("21st sign-up in an hour = %d %s", last.Code, last.Body)
	}
}
