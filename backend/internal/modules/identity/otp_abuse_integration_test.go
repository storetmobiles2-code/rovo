//go:build integration

package identity_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
)

func otpRequestWith(c *apptest.Client, p string, extra map[string]any) *apptest.Response {
	body := map[string]any{"phone": p, "channel": "SMS"}
	for k, v := range extra {
		body[k] = v
	}
	return c.Do(http.MethodPost, "/api/v1/auth/otp/request", body)
}

func wantCaptcha(t *testing.T, res *apptest.Response, what string) {
	t.Helper()
	if res.Code != http.StatusBadRequest || problemCode(res) != "CAPTCHA_FAILED" || res.JSON["captchaRequired"] != true {
		t.Fatalf("%s = %d %s, want 400 CAPTCHA_FAILED with captchaRequired", what, res.Code, res.Body)
	}
	if res.JSON["captchaSiteKey"] != "fake" || res.JSON["captchaProvider"] != "fake" || res.JSON["captchaAction"] != "otp_request" {
		t.Errorf("%s: widget fields = %v %v %v", what, res.JSON["captchaProvider"], res.JSON["captchaSiteKey"], res.JSON["captchaAction"])
	}
}

func problemCode(res *apptest.Response) string {
	s, _ := res.JSON["code"].(string)
	return s
}

// backdateChallenges moves a phone's challenges into the past so the resend cooldown is spent.
func backdateChallenges(t *testing.T, env *apptest.Env, p string, by time.Duration) {
	t.Helper()
	if _, err := env.DB.Pool.Exec(context.Background(),
		`UPDATE otp_challenges SET created_at = created_at - make_interval(secs => $2) WHERE phone_e164 = $1`, p, by.Seconds()); err != nil {
		t.Fatal(err)
	}
}

// awayFromWindowEdge waits out the last seconds of a fixed rate-limit window so a test that
// counts hits in one window is not split across two.
func awayFromWindowEdge(window time.Duration) {
	if left := time.Until(time.Now().Truncate(window).Add(window)); left < 5*time.Second {
		time.Sleep(left + time.Second)
	}
}

func identityService(t *testing.T, env *apptest.Env) identity.Service {
	t.Helper()
	svc, ok := env.App.Deps.Services[platform.ServiceIdentity].(identity.Service)
	if !ok {
		t.Fatal("identity service not registered")
	}
	return svc
}

func TestOTPBotChallengeAfterSoftIPLimit(t *testing.T) {
	env := apptest.New(t)
	c := env.Client(apptest.CustomerHost)
	awayFromWindowEdge(10 * time.Minute)

	// 20 sends from one IP (the soft limit) go through with no challenge.
	for i := range 20 {
		if res := otpRequest(c, fmt.Sprintf("+91900000%04d", 1000+i)); res.Code != http.StatusAccepted {
			t.Fatalf("send %d = %d %s", i+1, res.Code, res.Body)
		}
	}
	// The 21st needs the bot challenge.
	p := "+919000002000"
	wantCaptcha(t, otpRequest(c, p), "21st send without a token")
	wantCaptcha(t, otpRequestWith(c, p, map[string]any{"captchaToken": "fail-1"}), "21st send with a rejected token")
	if res := otpRequestWith(c, p, map[string]any{"captchaToken": "token-ok-1"}); res.Code != http.StatusAccepted {
		t.Fatalf("21st send with a valid token = %d %s", res.Code, res.Body)
	}
	// A token is single use.
	wantCaptcha(t, otpRequestWith(c, "+919000002001", map[string]any{"captchaToken": "token-ok-1"}), "replayed token")
	if res := otpRequestWith(c, "+919000002001", map[string]any{"captchaToken": "token-ok-2"}); res.Code != http.StatusAccepted {
		t.Fatalf("send with a fresh token = %d %s", res.Code, res.Body)
	}
	// The challenge is per request host's audience too: another app host is the same IP, so it is asked as well.
	wantCaptcha(t, otpRequest(env.Client(apptest.RiderHost), "+919000002002"), "rider app from the same IP")
}

func TestOTPStrictModeEngagesAt4xVolume(t *testing.T) {
	env := apptest.New(t)
	ctx := context.Background()
	svc := identityService(t, env)

	// A steady week of 100 sends an hour (the hour just before this one stays empty so no
	// history row falls inside the last 60 minutes), then 400 sends in the last few minutes: 4×.
	if _, err := env.DB.Pool.Exec(ctx, `INSERT INTO otp_challenges
		  (id, phone_e164, purpose, audience, channel, code_hmac, expires_at, created_at)
		SELECT gen_random_uuid(), '+919000000001', 'LOGIN', 'customer', 'SMS', '\x00'::bytea, ts + interval '5 minutes', ts
		FROM generate_series(2, 168) AS h, generate_series(0, 99) AS i,
		     LATERAL (SELECT date_trunc('hour', now()) - h * interval '1 hour' + (i % 50) * interval '1 minute' AS ts) t`); err != nil {
		t.Fatal(err)
	}
	addRecent := func(n int) {
		t.Helper()
		if _, err := env.DB.Pool.Exec(ctx, `INSERT INTO otp_challenges
			  (id, phone_e164, purpose, audience, channel, code_hmac, expires_at, created_at)
			SELECT gen_random_uuid(), '+919000000002', 'LOGIN', 'customer', 'SMS', '\x00'::bytea, now(), now() - i * interval '1 second'
			FROM generate_series(1, $1) AS i`, n); err != nil {
			t.Fatal(err)
		}
	}
	evaluate := func(want string) identity.BreakerState {
		t.Helper()
		st, err := svc.EvaluateOTPBreaker(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode != want {
			t.Fatalf("breaker = %+v, want mode %s", st, want)
		}
		return st
	}

	st := evaluate("NORMAL")
	if st.Baseline != 100 || st.LastHourSends != 0 {
		t.Fatalf("baseline = %+v, want baseline 100 and no recent sends", st)
	}
	c := env.Client(apptest.CustomerHost)
	if res := otpRequest(c, "+919000003000"); res.Code != http.StatusAccepted {
		t.Fatalf("normal mode send = %d %s", res.Code, res.Body)
	}

	addRecent(199) // 200 in the last hour with the real send above: 2×
	evaluate("ALERT")
	addRecent(200) // 400: 4×
	st = evaluate("STRICT")
	if st.Ratio < 4 {
		t.Errorf("ratio = %v, want >= 4", st.Ratio)
	}

	// Strict mode: everyone gets the bot challenge, known device or not.
	wantCaptcha(t, otpRequest(c, "+919000003001"), "strict mode send without a token")
	if res := otpRequestWith(c, "+919000003001", map[string]any{"captchaToken": "strict-ok"}); res.Code != http.StatusAccepted {
		t.Fatalf("strict mode send with a token = %d %s", res.Code, res.Body)
	}

	// Strict mode holds until volume falls back under 2×.
	if _, err := env.DB.Pool.Exec(ctx, `DELETE FROM otp_challenges WHERE id IN (
		SELECT id FROM otp_challenges WHERE phone_e164 = '+919000000002' LIMIT 150)`); err != nil {
		t.Fatal(err)
	}
	evaluate("STRICT") // about 2.5×
	if _, err := env.DB.Pool.Exec(ctx, `DELETE FROM otp_challenges WHERE phone_e164 = '+919000000002'`); err != nil {
		t.Fatal(err)
	}
	evaluate("NORMAL")
	if res := otpRequest(c, "+919000003002"); res.Code != http.StatusAccepted {
		t.Fatalf("send after strict mode ends = %d %s", res.Code, res.Body)
	}
}

func TestOTPChallengeOutageFailsClosedForNewDevices(t *testing.T) {
	env := apptest.New(t)
	env.Config.OTPStrictMode = true // ops override: every request needs the challenge
	t.Cleanup(func() { env.Config.OTPStrictMode = false })
	c := env.Client(apptest.CustomerHost)
	awayFromWindowEdge(10 * time.Minute)

	// A token the fake reports as "provider down": a new device is refused.
	res := otpRequestWith(c, phone, map[string]any{"captchaToken": "unavailable-1", "deviceInstallId": "brand-new-device"})
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("outage, new device = %d %s, want 503", res.Code, res.Body)
	}

	// A device that signed in to this phone before is let through (fail open, 1 per 10 min).
	env.Config.OTPStrictMode = false
	c.Login(phone)
	env.Config.OTPStrictMode = true
	backdateChallenges(t, env, phone, 20*time.Minute)
	device := "test-" + phone + "-" + apptest.CustomerHost
	res = otpRequestWith(c, phone, map[string]any{"captchaToken": "unavailable-2", "deviceInstallId": device})
	if res.Code != http.StatusAccepted {
		t.Fatalf("outage, known device = %d %s, want 202", res.Code, res.Body)
	}
	// The known device does not open the door for another phone.
	res = otpRequestWith(c, "+919000004000", map[string]any{"captchaToken": "unavailable-3", "deviceInstallId": device})
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("outage, known device but other phone = %d %s, want 503", res.Code, res.Body)
	}
	// The fail-open budget is one send per 10 minutes for the phone.
	backdateChallenges(t, env, phone, 20*time.Minute)
	res = otpRequestWith(c, phone, map[string]any{"captchaToken": "unavailable-4", "deviceInstallId": device})
	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("second fail-open send = %d %s, want 429", res.Code, res.Body)
	}
}

func TestOTPNewDeviceVelocityNeedsChallenge(t *testing.T) {
	env := apptest.New(t)
	c := env.Client(apptest.CustomerHost)
	p := "+919000005000"
	newDev := map[string]any{"deviceInstallId": "fresh-device"}

	for i := range 2 {
		if res := otpRequestWith(c, p, newDev); res.Code != http.StatusAccepted {
			t.Fatalf("send %d = %d %s", i+1, res.Code, res.Body)
		}
		backdateChallenges(t, env, p, 2*time.Minute) // spend the cooldown, stay in the 15 min lookback
	}
	wantCaptcha(t, otpRequestWith(c, p, newDev), "3rd quick send from a new device")
	if res := otpRequestWith(c, p, map[string]any{"deviceInstallId": "fresh-device", "captchaToken": "velocity-ok"}); res.Code != http.StatusAccepted {
		t.Fatalf("3rd send with a token = %d %s", res.Code, res.Body)
	}

	// A device that has signed in before is not asked for quick resends.
	q := "+919000005001"
	c.Login(q)
	known := map[string]any{"deviceInstallId": "test-" + q + "-" + apptest.CustomerHost}
	for i := range 3 {
		backdateChallenges(t, env, q, 3*time.Minute)
		if res := otpRequestWith(c, q, known); res.Code != http.StatusAccepted {
			t.Fatalf("known device send %d = %d %s", i+1, res.Code, res.Body)
		}
	}
}

func TestOTPLockAfterTenFailedVerifies(t *testing.T) {
	env := apptest.New(t)
	c := env.Client(apptest.CustomerHost)
	p := "+919000006000"
	awayFromWindowEdge(time.Hour)
	var real string
	wrong := func(challengeID any) *apptest.Response {
		bad := "000000"
		if real == bad {
			bad = "111111"
		}
		return c.Do(http.MethodPost, "/api/v1/auth/otp/verify", map[string]any{
			"challengeId": challengeID, "code": bad, "deviceInstallId": "lock-device"})
	}
	newChallenge := func() any {
		t.Helper()
		backdateChallenges(t, env, p, 20*time.Minute)
		res := otpRequest(c, p)
		if res.Code != http.StatusAccepted {
			t.Fatalf("otp request = %d %s", res.Code, res.Body)
		}
		real = env.OTP(p)
		return res.JSON["challengeId"]
	}

	// Two challenges of five wrong codes each: the 10th wrong code in the hour locks the phone.
	var last *apptest.Response
	for range 2 {
		ch := newChallenge()
		for range 5 {
			last = wrong(ch)
		}
	}
	if last.Code != http.StatusTooManyRequests || problemCode(last) != "RATE_LIMITED" {
		t.Fatalf("10th wrong code = %d %s, want 429 RATE_LIMITED", last.Code, last.Body)
	}
	if ra, _ := strconv.Atoi(last.Header().Get("Retry-After")); ra < 3500 || ra > 3601 {
		t.Errorf("Retry-After = %q, want about an hour", last.Header().Get("Retry-After"))
	}
	if m, ok := env.App.Outbox.Latest("WHATSAPP", p); !ok || m.Body != "rovo_login_paused" || m.Meta["p1"] == "" {
		t.Errorf("lock notice = %+v %v, want WhatsApp template rovo_login_paused", m, ok)
	}

	// While locked: no new code, and no verify.
	backdateChallenges(t, env, p, 20*time.Minute)
	if res := otpRequest(c, p); res.Code != http.StatusTooManyRequests {
		t.Fatalf("request while locked = %d %s, want 429", res.Code, res.Body)
	}
	var lockedUntil time.Time
	if err := env.DB.Pool.QueryRow(context.Background(), `SELECT locked_until FROM otp_phone_locks`).Scan(&lockedUntil); err != nil {
		t.Fatal(err)
	}
	if d := time.Until(lockedUntil); d < 55*time.Minute || d > 61*time.Minute {
		t.Errorf("locked for %v, want 1 h", d)
	}
}
