//go:build integration

package identity_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

const (
	reviewPhone = "+919812345670"
	reviewCode  = "804213"
)

func reviewEnv(t *testing.T) *apptest.Env {
	t.Helper()
	return apptest.NewWith(t, map[string]string{"ROVO_REVIEWER_LOGINS": reviewPhone + ":" + reviewCode})
}

func verify(c *apptest.Client, challenge any, code string) *apptest.Response {
	return c.Do(http.MethodPost, "/api/v1/auth/otp/verify", map[string]any{"challengeId": challenge, "code": code, "deviceInstallId": "reviewer"})
}

func text(t *testing.T, env *apptest.Env, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := env.DB.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func run(t *testing.T, env *apptest.Env, sql string, args ...any) {
	t.Helper()
	if _, err := env.DB.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func wantProblem(t *testing.T, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Code != status || problemCode(res) != code {
		t.Fatalf("got %d %s, want %d %s", res.Code, res.Body, status, code)
	}
}

func TestReviewSignIn(t *testing.T) {
	env := reviewEnv(t)
	c := env.Client(apptest.CustomerHost)
	req := otpRequest(c, reviewPhone)
	if req.Code != http.StatusAccepted {
		t.Fatalf("request = %d %s", req.Code, req.Body)
	}
	// No message goes out, and the answer looks like any other.
	if _, sent := env.App.Outbox.Latest("OTP", reviewPhone); sent {
		t.Error("a review sign-in must not send a message")
	}
	other := otpRequest(env.Client(apptest.CustomerHost), "+919812345679")
	if len(other.JSON) != len(req.JSON) || other.JSON["channel"] != req.JSON["channel"] {
		t.Errorf("the answers differ: %v and %v", req.JSON, other.JSON)
	}

	res := verify(c, req.JSON["challengeId"], reviewCode)
	if res.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", res.Code, res.Body)
	}
	user := res.JSON["user"].(map[string]any)
	roles := user["roles"].([]any)
	if len(roles) != 1 || roles[0].(map[string]any)["role"] != "CUSTOMER" || user["fullName"] != "Test (app review)" {
		t.Errorf("user = %v", user)
	}
	if got := text(t, env, `SELECT array_to_string(amr, ',') FROM sessions`); got != "otp,review" {
		t.Errorf("amr = %s", got)
	}
	if got := text(t, env, `SELECT count(*)::text FROM audit_logs WHERE action = 'auth.review_login' AND outcome = 'SUCCESS'`); got != "1" {
		t.Errorf("audit rows = %s", got)
	}
	if got := text(t, env, `SELECT count(*)::text FROM otp_challenges WHERE provider = 'REVIEW'`); got != "1" {
		t.Errorf("review challenges = %s", got)
	}
	if r := c.Do(http.MethodPost, "/api/v1/auth/refresh", nil); r.Code != http.StatusOK {
		t.Errorf("refresh = %d %s", r.Code, r.Body)
	}
	// A challenge is used once.
	wantProblem(t, verify(c, req.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_EXPIRED")

	// The reviewer can delete the account with the same code (both stores check this).
	del := c.Do(http.MethodPost, "/api/v1/me/erasure-request/otp", nil)
	if del.Code != http.StatusAccepted {
		t.Fatalf("deletion code = %d %s", del.Code, del.Body)
	}
	if r := c.Do(http.MethodPost, "/api/v1/me/erasure-request", map[string]any{"challengeId": del.JSON["challengeId"], "code": reviewCode}); r.Code != http.StatusAccepted {
		t.Fatalf("deletion = %d %s", r.Code, r.Body)
	}
}

func TestReviewCodeOnlyWorksForItsOwnNumberAndApp(t *testing.T) {
	env := reviewEnv(t)
	c := env.Client(apptest.CustomerHost)
	// Any other number gets a random code by message; the review code does not open it.
	const other = "+919812345679"
	req := otpRequest(c, other)
	if env.OTP(other) != reviewCode {
		wantProblem(t, verify(c, req.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_INVALID")
	}
	// On the partner apps the review number is a number like any other.
	for _, host := range []string{apptest.RestaurantHost, apptest.RiderHost} {
		backdateChallenges(t, env, reviewPhone, 20*time.Minute)
		p := env.Client(host)
		req := otpRequest(p, reviewPhone)
		if req.Code != http.StatusAccepted {
			t.Fatalf("%s request = %d %s", host, req.Code, req.Body)
		}
		if env.OTP(reviewPhone) != reviewCode {
			wantProblem(t, verify(p, req.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_INVALID")
		}
	}
	// A customer-app review challenge cannot be redeemed on another app.
	backdateChallenges(t, env, reviewPhone, 20*time.Minute)
	req = otpRequest(c, reviewPhone)
	for _, host := range []string{apptest.RestaurantHost, apptest.RiderHost, apptest.AdminHost} {
		if res := verify(env.Client(host), req.JSON["challengeId"], reviewCode); res.Code == http.StatusOK {
			t.Errorf("%s accepted a customer review code", host)
		}
	}
}

func TestReviewSignInIsOffByDefault(t *testing.T) {
	env := apptest.New(t)
	c := env.Client(apptest.CustomerHost)
	req := otpRequest(c, reviewPhone)
	if _, sent := env.App.Outbox.Latest("OTP", reviewPhone); !sent {
		t.Error("with nothing configured the number gets a normal code")
	}
	if env.OTP(reviewPhone) != reviewCode {
		wantProblem(t, verify(c, req.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_INVALID")
	}
}

func TestReviewSignInKeepsTheLimits(t *testing.T) {
	awayFromWindowEdge(time.Hour)
	env := reviewEnv(t)
	c := env.Client(apptest.CustomerHost)
	req := otpRequest(c, reviewPhone)
	wantProblem(t, otpRequest(c, reviewPhone), http.StatusTooManyRequests, "OTP_RESEND_TOO_SOON")
	for range 4 {
		wantProblem(t, verify(c, req.JSON["challengeId"], "111111"), http.StatusUnprocessableEntity, "OTP_INVALID")
	}
	wantProblem(t, verify(c, req.JSON["challengeId"], "111111"), http.StatusUnprocessableEntity, "OTP_ATTEMPTS_EXCEEDED")
	wantProblem(t, verify(c, req.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_ATTEMPTS_EXCEEDED")

	// Ten wrong codes in an hour lock the number, the right code included.
	backdateChallenges(t, env, reviewPhone, 20*time.Minute)
	req = otpRequest(c, reviewPhone)
	for range 4 {
		verify(c, req.JSON["challengeId"], "111111")
	}
	wantProblem(t, verify(c, req.JSON["challengeId"], "111111"), http.StatusTooManyRequests, "RATE_LIMITED")
	if res := verify(c, req.JSON["challengeId"], reviewCode); res.Code == http.StatusOK {
		t.Error("a locked number signed in")
	}
	backdateChallenges(t, env, reviewPhone, 20*time.Minute)
	wantProblem(t, otpRequest(c, reviewPhone), http.StatusTooManyRequests, "RATE_LIMITED")
}

// TestReviewSignInNeverOpensMoreThanACustomer: a number that belongs to an owner, a rider or a
// staff member is refused, and a role granted later ends the session.
func TestReviewSignInNeverOpensMoreThanACustomer(t *testing.T) {
	const seededOwner, seededRider = "+919999900011", "+919999900021"
	env := apptest.NewWith(t, map[string]string{
		"ROVO_REVIEWER_LOGINS": seededOwner + ":" + reviewCode + "," + seededRider + ":580246," + reviewPhone + ":690275"})
	env.Seed()
	for phone, code := range map[string]string{seededOwner: reviewCode, seededRider: "580246"} {
		c := env.Client(apptest.CustomerHost)
		req := otpRequest(c, phone)
		wantProblem(t, verify(c, req.JSON["challengeId"], code), http.StatusForbidden, "ACCOUNT_BLOCKED")
		if c.Cookie("rovo_at") != nil {
			t.Errorf("%s got a session", phone)
		}
	}
	if got := text(t, env, `SELECT count(*)::text FROM audit_logs WHERE action = 'auth.review_login' AND outcome = 'DENIED'`); got != "2" {
		t.Errorf("denied audit rows = %s", got)
	}
	if got := text(t, env, `SELECT count(*)::text FROM sessions`); got != "0" {
		t.Errorf("sessions = %s", got)
	}

	c := env.Client(apptest.CustomerHost)
	req := otpRequest(c, reviewPhone)
	if res := verify(c, req.JSON["challengeId"], "690275"); res.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", res.Code, res.Body)
	}
	for _, path := range []string{"/api/v1/partner/restaurants", "/api/v1/rider/me", "/api/v1/admin/restaurants"} {
		if res := c.Do(http.MethodGet, path, nil); res.Code != http.StatusForbidden && res.Code != http.StatusUnauthorized && res.Code != http.StatusNotFound {
			t.Errorf("GET %s with a review session = %d", path, res.Code)
		}
	}
	run(t, env, `INSERT INTO user_roles (id, user_id, role, city_id, granted_at)
		SELECT gen_random_uuid(), u.id, 'RIDER', c.id, now() FROM users u, cities c WHERE u.phone_e164 = $1 LIMIT 1`, reviewPhone)
	wantProblem(t, c.Do(http.MethodPost, "/api/v1/auth/refresh", nil), http.StatusUnauthorized, "SESSION_REVOKED")
}

// TestReviewSignInEndsWithTheConfiguration: taking the number out ends the open session and any
// code already asked for.
func TestReviewSignInEndsWithTheConfiguration(t *testing.T) {
	env := reviewEnv(t)
	c := env.Client(apptest.CustomerHost)
	req := otpRequest(c, reviewPhone)
	if res := verify(c, req.JSON["challengeId"], reviewCode); res.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", res.Code, res.Body)
	}
	backdateChallenges(t, env, reviewPhone, 20*time.Minute)
	late := env.Client(apptest.CustomerHost)
	pending := otpRequest(late, reviewPhone)

	env.Config.ReviewerLogins = nil // what a restart without the setting does
	wantProblem(t, verify(late, pending.JSON["challengeId"], reviewCode), http.StatusUnprocessableEntity, "OTP_EXPIRED")
	wantProblem(t, c.Do(http.MethodPost, "/api/v1/auth/refresh", nil), http.StatusUnauthorized, "SESSION_REVOKED")
	if got := text(t, env, `SELECT count(*)::text FROM sessions WHERE revoked_at IS NULL`); got != "0" {
		t.Errorf("open sessions = %s", got)
	}
}

func TestReviewCodeIsNotStoredInClear(t *testing.T) {
	env := reviewEnv(t)
	otpRequest(env.Client(apptest.CustomerHost), reviewPhone)
	row := text(t, env, `SELECT row_to_json(c)::text FROM otp_challenges c`)
	if strings.Contains(row, reviewCode) {
		t.Errorf("the challenge row holds the code: %s", row)
	}
	if slices.Contains([]string{"", "NULL"}, row) {
		t.Fatal("no challenge row")
	}
}
