//go:build integration

package identity_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
)

const (
	adminPassword    = "violet-harbour-lantern-42"
	newAdminPassword = "copper-meadow-whistle-77" // gitleaks:allow (test-only)
	wrongPassword    = "wrong-password-1234"
)

func totpAt(t *testing.T, secret string, offset time.Duration) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, time.Now().Add(offset))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func adminLogin(c *apptest.Client, email, password string) *apptest.Response {
	return c.Do(http.MethodPost, "/api/v1/auth/admin/login", map[string]any{"email": email, "password": password})
}

func adminMFA(c *apptest.Client, token string, body map[string]any) *apptest.Response {
	body["mfaToken"] = token
	return c.Do(http.MethodPost, "/api/v1/auth/admin/mfa", body)
}

func code(res *apptest.Response) string {
	s, _ := res.JSON["code"].(string)
	return s
}

// resetReplayGuard lets a test reuse TOTP codes from the current window.
func resetReplayGuard(t *testing.T, env *apptest.Env) {
	t.Helper()
	if _, err := env.DB.Pool.Exec(context.Background(), `UPDATE admin_credentials SET totp_last_step = NULL`); err != nil {
		t.Fatal(err)
	}
}

// setUpAdmin bootstraps a super admin, completes the setup link and returns the TOTP secret and
// recovery codes.
func setUpAdmin(t *testing.T, env *apptest.Env, email string) (string, []string) {
	t.Helper()
	res, err := identity.BootstrapAdmin(context.Background(), env.DB.Pool, email, "First Admin", time.Now())
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	c := env.Client(apptest.AdminHost)
	start := c.Do(http.MethodPost, "/api/v1/auth/admin/setup/start", map[string]any{"token": res.Token})
	if start.Code != http.StatusOK || start.JSON["email"] != email {
		t.Fatalf("setup start = %d %s", start.Code, start.Body)
	}
	secret, _ := start.JSON["totpSecret"].(string)
	uri, _ := start.JSON["totpUri"].(string)
	if secret == "" || !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("setup start missing secret: %v", start.JSON)
	}

	weak := c.Do(http.MethodPost, "/api/v1/auth/admin/setup/complete",
		map[string]any{"token": res.Token, "password": "password1234", "totp": totpAt(t, secret, 0)})
	if weak.Code != http.StatusBadRequest || !strings.Contains(weak.Body.String(), "PASSWORD_COMMON") {
		t.Fatalf("weak password = %d %s, want 400 PASSWORD_COMMON", weak.Code, weak.Body)
	}
	wrongCode := c.Do(http.MethodPost, "/api/v1/auth/admin/setup/complete",
		map[string]any{"token": res.Token, "password": adminPassword, "totp": "000000"})
	if wrongCode.Code != http.StatusBadRequest || !strings.Contains(wrongCode.Body.String(), "TOTP_INVALID") {
		t.Fatalf("wrong setup code = %d %s, want 400 TOTP_INVALID", wrongCode.Code, wrongCode.Body)
	}

	done := c.Do(http.MethodPost, "/api/v1/auth/admin/setup/complete",
		map[string]any{"token": res.Token, "password": adminPassword, "totp": totpAt(t, secret, 0)})
	if done.Code != http.StatusOK {
		t.Fatalf("setup complete = %d %s", done.Code, done.Body)
	}
	raw, _ := done.JSON["recoveryCodes"].([]any)
	if len(raw) != 10 {
		t.Fatalf("recovery codes = %v, want 10", raw)
	}
	codes := make([]string, len(raw))
	for i, v := range raw {
		codes[i] = v.(string)
	}
	again := c.Do(http.MethodPost, "/api/v1/auth/admin/setup/start", map[string]any{"token": res.Token})
	if again.Code != http.StatusUnauthorized || code(again) != "SETUP_LINK_INVALID" {
		t.Fatalf("reused setup link = %d %s, want 401 SETUP_LINK_INVALID", again.Code, again.Body)
	}
	resetReplayGuard(t, env)
	return secret, codes
}

func signIn(t *testing.T, env *apptest.Env, email, secret string) *apptest.Client {
	t.Helper()
	c := env.Client(apptest.AdminHost)
	login := adminLogin(c, email, adminPassword)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body)
	}
	resetReplayGuard(t, env)
	res := adminMFA(c, login.JSON["mfaToken"].(string), map[string]any{"totp": totpAt(t, secret, 0)})
	if res.Code != http.StatusOK {
		t.Fatalf("mfa = %d %s", res.Code, res.Body)
	}
	return c
}

func TestAdminSeededLoginWithTOTP(t *testing.T) {
	env := apptest.New(t)
	adm := env.Seed().Admin
	if adm.Password == "" || adm.TOTPSecret == "" {
		t.Fatalf("seed did not generate admin credentials: %+v", adm)
	}
	c := env.Client(apptest.AdminHost)

	login := adminLogin(c, strings.ToUpper(adm.Email), adm.Password)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body)
	}
	token, _ := login.JSON["mfaToken"].(string)
	if token == "" {
		t.Fatalf("no mfaToken: %v", login.JSON)
	}
	if res := adminMFA(c, token, map[string]any{"totp": "000000"}); res.Code != http.StatusUnauthorized || code(res) != "MFA_INVALID" {
		t.Fatalf("wrong code = %d %s, want 401 MFA_INVALID", res.Code, res.Body)
	}
	totp := totpAt(t, adm.TOTPSecret, 0)
	res := adminMFA(c, token, map[string]any{"totp": totp})
	if res.Code != http.StatusOK {
		t.Fatalf("mfa = %d %s", res.Code, res.Body)
	}
	if res.JSON["mustChangePassword"] != true {
		t.Errorf("mustChangePassword = %v, want true for a generated seed password", res.JSON["mustChangePassword"])
	}
	user, _ := res.JSON["user"].(map[string]any)
	if user["kind"] != "STAFF" {
		t.Errorf("user = %v", user)
	}
	at := c.Cookie("rovo_at")
	if at == nil || at.SameSite != http.SameSiteStrictMode {
		t.Fatalf("admin access cookie = %+v, want SameSite=Strict", at)
	}
	if me := c.Do(http.MethodGet, "/api/v1/me", nil); me.Code != http.StatusOK {
		t.Fatalf("/me = %d %s", me.Code, me.Body)
	}
	if res := adminMFA(c, token, map[string]any{"totp": totp}); res.Code != http.StatusUnauthorized {
		t.Errorf("reused mfa token = %d, want 401", res.Code)
	}

	// The same code cannot open a second session (replay guard).
	c2 := env.Client(apptest.AdminHost)
	login2 := adminLogin(c2, adm.Email, adm.Password)
	if res := adminMFA(c2, login2.JSON["mfaToken"].(string), map[string]any{"totp": totp}); res.Code != http.StatusUnauthorized {
		t.Errorf("replayed totp = %d, want 401", res.Code)
	}

	ctx := context.Background()
	var amr []string
	if err := env.DB.Pool.QueryRow(ctx, `SELECT amr FROM sessions WHERE user_id = $1 AND revoked_at IS NULL`, adm.UserID).Scan(&amr); err != nil {
		t.Fatal(err)
	}
	if strings.Join(amr, ",") != "pwd,totp" {
		t.Errorf("amr = %v", amr)
	}
	var audits int
	if err := env.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id = $1 AND action = 'admin.login.succeeded'`,
		adm.UserID).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("success audits = %d (err %v), want 1", audits, err)
	}

	logout := c.Do(http.MethodPost, "/api/v1/auth/logout", nil)
	if logout.Code != http.StatusNoContent || !strings.Contains(logout.Header().Get("Clear-Site-Data"), `"storage"`) {
		t.Errorf("logout = %d Clear-Site-Data=%q", logout.Code, logout.Header().Get("Clear-Site-Data"))
	}
}

func TestAdminLoginFailuresAreThrottled(t *testing.T) {
	env := apptest.New(t)
	adm := env.Seed().Admin
	c := env.Client(apptest.AdminHost)

	unknown := adminLogin(c, "nobody@rovo.test", "some-password-1234")
	wrong := adminLogin(c, adm.Email, "not-the-password-1234")
	for _, res := range []*apptest.Response{unknown, wrong} {
		if res.Code != http.StatusUnauthorized || code(res) != "INVALID_CREDENTIALS" {
			t.Fatalf("bad login = %d %s, want 401 INVALID_CREDENTIALS", res.Code, res.Body)
		}
	}
	if unknown.JSON["detail"] != wrong.JSON["detail"] {
		t.Errorf("unknown and wrong answers differ: %v vs %v", unknown.JSON, wrong.JSON)
	}

	// After three failures the next attempt waits, even with the right password.
	for range 2 {
		adminLogin(c, adm.Email, "not-the-password-1234")
	}
	if res := adminLogin(c, adm.Email, adm.Password); res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("throttled login = %d %s, want 429 with Retry-After", res.Code, res.Body)
	}

	// Ten failures in an hour lock the email for 15 minutes.
	ctx := context.Background()
	if _, err := env.DB.Pool.Exec(ctx, `UPDATE admin_login_throttle SET failures = 9, last_failed_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	adminLogin(c, adm.Email, "not-the-password-1234")
	if _, err := env.DB.Pool.Exec(ctx, `UPDATE admin_login_throttle SET last_failed_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	res := adminLogin(c, adm.Email, adm.Password)
	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login = %d %s, want 429", res.Code, res.Body)
	}
	var locked int
	if err := env.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id = $1 AND action = 'admin.login.locked'`,
		adm.UserID).Scan(&locked); err != nil || locked != 1 {
		t.Errorf("lock audits = %d (err %v), want 1", locked, err)
	}

	// Admin login exists only on the admin host.
	if res := adminLogin(env.Client(apptest.CustomerHost), adm.Email, adm.Password); res.Code != http.StatusNotFound {
		t.Errorf("customer host admin login = %d, want 404", res.Code)
	}
}

func TestAdminTOTPFailuresLockTheAccount(t *testing.T) {
	env := apptest.New(t)
	adm := env.Seed().Admin
	c := env.Client(apptest.AdminHost)
	login := adminLogin(c, adm.Email, adm.Password)
	token := login.JSON["mfaToken"].(string)
	var last *apptest.Response
	for range 5 {
		last = adminMFA(c, token, map[string]any{"totp": "000000"})
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("fifth wrong code = %d %s, want 429", last.Code, last.Body)
	}
	if res := adminLogin(c, adm.Email, adm.Password); res.Code != http.StatusTooManyRequests {
		t.Errorf("login while locked = %d, want 429", res.Code)
	}
}

func TestAdminSetupRecoveryCodeAndReenrol(t *testing.T) {
	env := apptest.New(t)
	const email = "first.admin@rovo.test"
	secret, codes := setUpAdmin(t, env, email)

	if _, err := identity.BootstrapAdmin(context.Background(), env.DB.Pool, "second@rovo.test", "Second", time.Now()); !errors.Is(err, identity.ErrSuperAdminExists) {
		t.Fatalf("second bootstrap err = %v, want ErrSuperAdminExists", err)
	}

	c := env.Client(apptest.AdminHost)
	login := adminLogin(c, email, adminPassword)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body)
	}
	// Recovery codes are case- and separator-insensitive.
	typed := strings.ToLower(strings.ReplaceAll(codes[0], "-", " "))
	res := adminMFA(c, login.JSON["mfaToken"].(string), map[string]any{"recoveryCode": typed})
	if res.Code != http.StatusOK || res.JSON["totpReenrolRequired"] != true || res.JSON["mustChangePassword"] != false {
		t.Fatalf("recovery login = %d %s", res.Code, res.Body)
	}

	c2 := env.Client(apptest.AdminHost)
	login2 := adminLogin(c2, email, adminPassword)
	if res := adminMFA(c2, login2.JSON["mfaToken"].(string), map[string]any{"recoveryCode": codes[0]}); res.Code != http.StatusUnauthorized {
		t.Errorf("reused recovery code = %d, want 401", res.Code)
	}

	// Re-enrolment after a recovery code needs no step-up.
	enrol := c.Do(http.MethodPost, "/api/v1/auth/admin/totp/enrol", nil)
	if enrol.Code != http.StatusOK {
		t.Fatalf("enrol = %d %s", enrol.Code, enrol.Body)
	}
	newSecret := enrol.JSON["totpSecret"].(string)
	if newSecret == secret {
		t.Fatal("re-enrolment reused the old secret")
	}
	confirm := c.Do(http.MethodPost, "/api/v1/auth/admin/totp/confirm", map[string]any{"totp": totpAt(t, newSecret, 0)})
	if confirm.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s", confirm.Code, confirm.Body)
	}
	if fresh, _ := confirm.JSON["recoveryCodes"].([]any); len(fresh) != 10 {
		t.Errorf("new recovery codes = %v", fresh)
	}

	// The old recovery codes and the old authenticator no longer work.
	c3 := env.Client(apptest.AdminHost)
	login3 := adminLogin(c3, email, adminPassword)
	if res := adminMFA(c3, login3.JSON["mfaToken"].(string), map[string]any{"recoveryCode": codes[1]}); res.Code != http.StatusUnauthorized {
		t.Errorf("old recovery code = %d, want 401", res.Code)
	}
	resetReplayGuard(t, env)
	login4 := adminLogin(c3, email, adminPassword)
	if res := adminMFA(c3, login4.JSON["mfaToken"].(string), map[string]any{"totp": totpAt(t, secret, 0)}); res.Code != http.StatusUnauthorized {
		t.Errorf("old authenticator = %d, want 401", res.Code)
	}
	signIn(t, env, email, newSecret)
}

func TestAdminStepUpAndPasswordChange(t *testing.T) {
	env := apptest.New(t)
	const email = "stepper@rovo.test"
	secret, _ := setUpAdmin(t, env, email)
	other := signIn(t, env, email, secret)
	c := signIn(t, env, email, secret)
	ctx := context.Background()

	if _, err := env.DB.Pool.Exec(ctx, `UPDATE sessions SET step_up_at = now() - interval '10 minutes'`); err != nil {
		t.Fatal(err)
	}
	change := map[string]any{"currentPassword": adminPassword, "newPassword": newAdminPassword}
	if res := c.Do(http.MethodPost, "/api/v1/auth/admin/password", change); res.Code != http.StatusUnauthorized || code(res) != "STEP_UP_REQUIRED" {
		t.Fatalf("change without step-up = %d %s, want 401 STEP_UP_REQUIRED", res.Code, res.Body)
	}
	if res := c.Do(http.MethodPost, "/api/v1/auth/admin/totp/enrol", nil); res.Code != http.StatusUnauthorized || code(res) != "STEP_UP_REQUIRED" {
		t.Fatalf("enrol without step-up = %d %s, want 401 STEP_UP_REQUIRED", res.Code, res.Body)
	}
	resetReplayGuard(t, env)
	step := c.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": totpAt(t, secret, 0)})
	if step.Code != http.StatusOK || step.JSON["stepUpExpiresAt"] == nil {
		t.Fatalf("step-up = %d %s", step.Code, step.Body)
	}
	bad := map[string]any{"currentPassword": wrongPassword, "newPassword": newAdminPassword}
	if res := c.Do(http.MethodPost, "/api/v1/auth/admin/password", bad); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "PASSWORD_INCORRECT") {
		t.Fatalf("wrong current password = %d %s", res.Code, res.Body)
	}
	if res := c.Do(http.MethodPost, "/api/v1/auth/admin/password", change); res.Code != http.StatusNoContent {
		t.Fatalf("password change = %d %s", res.Code, res.Body)
	}
	if res := other.Do(http.MethodGet, "/api/v1/me", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("other session after password change = %d, want 401", res.Code)
	}
	if res := c.Do(http.MethodGet, "/api/v1/me", nil); res.Code != http.StatusOK {
		t.Errorf("own session after password change = %d, want 200", res.Code)
	}
	if res := adminLogin(env.Client(apptest.AdminHost), email, newAdminPassword); res.Code != http.StatusOK {
		t.Errorf("login with new password = %d %s", res.Code, res.Body)
	}
}

func TestAdminSessionCapAndInactivity(t *testing.T) {
	env := apptest.New(t)
	const email = "capped@rovo.test"
	secret, _ := setUpAdmin(t, env, email)
	first := signIn(t, env, email, secret)
	signIn(t, env, email, secret)
	third := signIn(t, env, email, secret)
	if res := first.Do(http.MethodGet, "/api/v1/me", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("oldest session after a third sign-in = %d, want 401", res.Code)
	}
	ctx := context.Background()
	var limited int
	if err := env.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE revoke_reason = 'SESSION_LIMIT'`).Scan(&limited); err != nil || limited != 1 {
		t.Errorf("SESSION_LIMIT revocations = %d (err %v), want 1", limited, err)
	}

	svc, ok := env.App.Deps.Service("identity").(interface {
		DisableInactiveAdmins(context.Context) ([]uuid.UUID, error)
	})
	if !ok {
		t.Fatal("identity service does not expose DisableInactiveAdmins")
	}
	if ids, err := svc.DisableInactiveAdmins(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("active admin disabled: %v %v", ids, err)
	}
	if _, err := env.DB.Pool.Exec(ctx, `UPDATE users SET last_active_at = now() - interval '61 days' WHERE email = $1`, email); err != nil {
		t.Fatal(err)
	}
	if ids, err := svc.DisableInactiveAdmins(ctx); err != nil || len(ids) != 1 {
		t.Fatalf("inactive admins disabled = %v (err %v), want 1", ids, err)
	}
	if res := third.Do(http.MethodGet, "/api/v1/me", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("session of a disabled admin = %d, want 401", res.Code)
	}
	if res := adminLogin(env.Client(apptest.AdminHost), email, adminPassword); res.Code != http.StatusForbidden || code(res) != "ACCOUNT_BLOCKED" {
		t.Errorf("disabled admin login = %d %s, want 403 ACCOUNT_BLOCKED", res.Code, res.Body)
	}
	// With every super admin gone, bootstrap may run again and re-arms the same account.
	res, err := identity.BootstrapAdmin(ctx, env.DB.Pool, email, "Capped Admin", time.Now())
	if err != nil {
		t.Fatalf("re-bootstrap: %v", err)
	}
	if !strings.HasPrefix(res.Token, "aset_") || url.QueryEscape(res.Token) != res.Token {
		t.Errorf("setup token %q is not URL-safe", res.Token)
	}
}
