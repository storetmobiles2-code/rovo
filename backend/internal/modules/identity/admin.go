package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Admin authentication policy (doc 12 §3, backlog E02-S07).
const (
	adminMFATTL            = 5 * time.Minute  // password step → MFA step
	adminStepUpWindow      = 5 * time.Minute  // a sensitive action needs a TOTP this recent
	adminSetupTTL          = 24 * time.Hour   // setup links are single use and expire
	adminThrottleWindow    = time.Hour        // password failures are counted per hour
	adminDelayAfter        = 3                // failures before the progressive delay starts
	adminLockAfter         = 10               // failures in the window that lock the email
	adminMaxDelay          = 60 * time.Second // cap on the progressive delay
	adminLockFor           = 15 * time.Minute // password or TOTP lockout
	adminTOTPLockAfter     = 5                // second-factor failures after a correct password
	adminRecoveryCodeCount = 10
	adminInactiveAfter     = 60 * day // staff accounts with no sign-in are disabled
	adminTOTPIssuer        = "Rovo Admin"
)

var adminEmailRe = regexp.MustCompile(`^[^@\s]{1,64}@[^@\s]{1,255}$`)

// adminTOTPAAD binds an admin's active TOTP secret to its row; it must equal seed.TOTPAAD.
func adminTOTPAAD(userID uuid.UUID) []byte {
	return []byte("admin_credentials.totp:" + userID.String())
}

// adminPendingTOTPAAD binds a not-yet-confirmed TOTP secret to its row.
func adminPendingTOTPAAD(userID uuid.UUID) []byte {
	return []byte("admin_credentials.totp_pending:" + userID.String())
}

func normaliseEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func (s *service) emailKey(email string) []byte { return auth.MAC(s.adminKey, []byte(email)) }

// recoveryCodeHash returns the stored form of a recovery code (hex HMAC of its normalised form).
func (s *service) recoveryCodeHash(code string) string {
	return hex.EncodeToString(auth.MAC(s.rcKey, []byte(normaliseRecoveryCode(code))))
}

// normaliseRecoveryCode upper-cases a code and drops spaces and dashes, so "abcde-fghij",
// "ABCDE FGHIJ" and "ABCDEFGHIJ" are the same code.
func normaliseRecoveryCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r == ' ' || r == '-' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// recoveryAlphabet is Crockford base32 without the look-alikes I, L, O and U.
const recoveryAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func newRecoveryCode() string {
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		panic("identity: crypto/rand failed: " + err.Error())
	}
	// 256 is a multiple of 32, so b%32 is uniform.
	out := make([]byte, 0, 11)
	for i, b := range raw {
		if i == 5 {
			out = append(out, '-')
		}
		out = append(out, recoveryAlphabet[int(b)%len(recoveryAlphabet)])
	}
	return string(out)
}

// dummyPasswordHash is verified against when the email is unknown so both paths cost one argon2id
// verification and take the same time.
func (s *service) dummyPasswordHash(ctx context.Context) string {
	s.dummyOnce.Do(func() {
		h, err := s.deps.Passwords.Hash(ctx, "rovo-timing-equaliser-"+auth.RandomToken(16))
		if err == nil {
			s.dummyHash = h
		}
	})
	return s.dummyHash
}

func invalidCredentials() *apperr.Error {
	return apperr.Unauthenticated(apperr.CodeInvalidCredentials, "Email or password is incorrect.")
}

func mfaInvalid() *apperr.Error {
	return apperr.Unauthenticated(apperr.CodeMFAInvalid, "That code is incorrect or has already been used.")
}

func setupLinkInvalid() *apperr.Error {
	return apperr.Unauthenticated(apperr.CodeSetupLinkInvalid, "This setup link is invalid or has expired. Ask an admin for a new one.")
}

func lockedFor(d time.Duration) *apperr.Error {
	return apperr.TooManyRequests(apperr.CodeRateLimited, max(int(d.Seconds())+1, 1))
}

// throttleWait is how long an email must wait before its next password attempt.
func throttleWait(now time.Time, failures int, windowStart, lastFailed time.Time, lockedUntil *time.Time) time.Duration {
	if lockedUntil != nil && lockedUntil.After(now) {
		return lockedUntil.Sub(now)
	}
	if !windowStart.Add(adminThrottleWindow).After(now) || failures < adminDelayAfter {
		return 0
	}
	delay := time.Duration(1<<min(failures-adminDelayAfter, 6)) * time.Second
	delay = min(delay, adminMaxDelay)
	if wait := lastFailed.Add(delay).Sub(now); wait > 0 {
		return wait
	}
	return 0
}

// ---- login (step 1) -------------------------------------------------------------------------

// AdminLoginInput is the password step of admin login.
type AdminLoginInput struct {
	Email, Password, IP, UserAgent string
}

// AdminChallenge is returned when the password is correct: present it with a second factor.
type AdminChallenge struct {
	MFAToken string
	Methods  []string
}

type adminAccount struct {
	userID       uuid.UUID
	email        string
	status       string
	passwordHash *string
	totpEnrolled bool
	lockedUntil  *time.Time
	roles        []string
}

func (s *service) loadAdminByEmail(ctx context.Context, q db.Querier, email string) (*adminAccount, error) {
	var a adminAccount
	var enrolledAt *time.Time
	err := q.QueryRow(ctx, `SELECT u.id, u.email::text, u.status, ac.password_hash, ac.totp_enrolled_at, ac.locked_until,
		       COALESCE((SELECT array_agg(role ORDER BY role) FROM user_roles r WHERE r.user_id = u.id AND r.revoked_at IS NULL), '{}')
		FROM users u JOIN admin_credentials ac ON ac.user_id = u.id
		WHERE u.kind = 'STAFF' AND u.email = $1 AND u.status <> 'ANONYMIZED'`, email).
		Scan(&a.userID, &a.email, &a.status, &a.passwordHash, &enrolledAt, &a.lockedUntil, &a.roles)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.totpEnrolled = enrolledAt != nil
	return &a, nil
}

// AdminLogin checks an admin's email and password and returns a short-lived MFA token. Unknown
// emails, wrong passwords and accounts with no password all answer 401 INVALID_CREDENTIALS after
// the same work, and failures are throttled per email whether or not the email exists.
func (s *service) AdminLogin(ctx context.Context, in AdminLoginInput) (AdminChallenge, error) {
	email := normaliseEmail(in.Email)
	if !adminEmailRe.MatchString(email) {
		return AdminChallenge{}, apperr.Validation(apperr.FieldError{Field: "email", Code: "INVALID_EMAIL", Detail: "Enter a valid email address."})
	}
	if s.deps.Passwords == nil {
		return AdminChallenge{}, apperr.Unavailable("", "Admin sign-in is not available right now.")
	}
	now := s.deps.Clock.Now()
	key := s.emailKey(email)

	var (
		failures              int
		windowStart, lastFail time.Time
		lockedUntil           *time.Time
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT failures, window_started_at, last_failed_at, locked_until
		FROM admin_login_throttle WHERE email_hmac = $1`, key).Scan(&failures, &windowStart, &lastFail, &lockedUntil)
	if err != nil && !db.IsNoRows(err) {
		return AdminChallenge{}, err
	}
	if err == nil {
		if wait := throttleWait(now, failures, windowStart, lastFail, lockedUntil); wait > 0 {
			return AdminChallenge{}, lockedFor(wait)
		}
	}

	acct, err := s.loadAdminByEmail(ctx, s.deps.Pool, email)
	if err != nil {
		return AdminChallenge{}, err
	}
	if acct != nil && acct.lockedUntil != nil && acct.lockedUntil.After(now) {
		return AdminChallenge{}, lockedFor(acct.lockedUntil.Sub(now))
	}

	password := normalisePassword(in.Password)
	hash := s.dummyPasswordHash(ctx)
	if acct != nil && acct.passwordHash != nil {
		hash = *acct.passwordHash
	}
	needsRehash, verr := s.deps.Passwords.Verify(ctx, hash, password)
	ok := verr == nil && acct != nil && acct.passwordHash != nil
	if verr != nil && !errors.Is(verr, auth.ErrPasswordMismatch) {
		return AdminChallenge{}, verr
	}
	if !ok {
		locked, err := s.recordPasswordFailure(ctx, key, now)
		if err != nil {
			return AdminChallenge{}, err
		}
		if acct != nil {
			s.auditAdmin(ctx, acct.userID, acct.roles, uuid.Nil, "admin.login.password_failed", adminaudit.OutcomeDenied, "")
			if locked {
				s.deps.Logger.WarnContext(ctx, "security.admin.login_locked", "user_id", acct.userID, "ip", in.IP)
				s.auditAdmin(ctx, acct.userID, acct.roles, uuid.Nil, "admin.login.locked", adminaudit.OutcomeDenied, "PASSWORD_FAILURES")
			}
		}
		return AdminChallenge{}, invalidCredentials()
	}
	if acct.status != "ACTIVE" {
		return AdminChallenge{}, apperr.Forbidden(apperr.CodeAccountBlocked, "This admin account is disabled. Ask an admin to re-enable it.")
	}
	if needsRehash {
		if h, err := s.deps.Passwords.Hash(ctx, password); err == nil {
			_, _ = s.deps.Pool.Exec(ctx, `UPDATE admin_credentials SET password_hash = $2 WHERE user_id = $1`, acct.userID, h)
		}
	}
	if _, err := s.deps.Pool.Exec(ctx, `DELETE FROM admin_login_throttle WHERE email_hmac = $1`, key); err != nil {
		return AdminChallenge{}, err
	}
	if !acct.totpEnrolled {
		return AdminChallenge{}, apperr.Forbidden(apperr.CodeMFARequired, "Finish setting up your account from your setup link first.")
	}

	token := "amfa_" + auth.RandomToken(32)
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		// One open challenge per admin: a new password step retires the previous one.
		if _, err := tx.Exec(ctx, `UPDATE admin_mfa_challenges SET used_at = $2 WHERE user_id = $1 AND used_at IS NULL`,
			acct.userID, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO admin_mfa_challenges (id, user_id, token_sha256, expires_at, created_ip, created_at)
			VALUES ($1, $2, $3, $4, $5::inet, $6)`,
			s.deps.IDs.NewID(), acct.userID, auth.HashToken(token), now.Add(adminMFATTL), nullIfEmpty(in.IP), now)
		return err
	})
	if err != nil {
		return AdminChallenge{}, err
	}
	return AdminChallenge{MFAToken: token, Methods: []string{"TOTP", "RECOVERY_CODE"}}, nil
}

// recordPasswordFailure counts a failed password for an email key and reports whether the
// failure locked it.
func (s *service) recordPasswordFailure(ctx context.Context, key []byte, now time.Time) (bool, error) {
	var failures int
	err := s.deps.Pool.QueryRow(ctx, `INSERT INTO admin_login_throttle (email_hmac, failures, window_started_at, last_failed_at)
		VALUES ($1, 1, $2, $2)
		ON CONFLICT (email_hmac) DO UPDATE SET
		  failures = CASE WHEN admin_login_throttle.window_started_at <= $2::timestamptz - $3::interval
		                  THEN 1 ELSE admin_login_throttle.failures + 1 END,
		  window_started_at = CASE WHEN admin_login_throttle.window_started_at <= $2::timestamptz - $3::interval
		                  THEN $2 ELSE admin_login_throttle.window_started_at END,
		  last_failed_at = $2
		RETURNING failures`, key, now, adminThrottleWindow).Scan(&failures)
	if err != nil {
		return false, err
	}
	if failures < adminLockAfter {
		return false, nil
	}
	_, err = s.deps.Pool.Exec(ctx, `UPDATE admin_login_throttle SET locked_until = $2, failures = 0, window_started_at = $3
		WHERE email_hmac = $1`, key, now.Add(adminLockFor), now)
	return true, err
}

// ---- MFA (step 2) ---------------------------------------------------------------------------

// AdminMFAInput is the second step of admin login: exactly one of TOTP or RecoveryCode.
type AdminMFAInput struct {
	MFAToken, TOTP, RecoveryCode, IP, UserAgent string
}

// AdminSession is a signed-in admin session with the follow-ups the app must show.
type AdminSession struct {
	Tokens
	MustChangePassword  bool
	TOTPReenrolRequired bool
}

// adminCreds is the admin_credentials row a second factor is checked against (locked FOR UPDATE).
type adminCreds struct {
	userID             uuid.UUID
	secretEnc          []byte
	keyID              *string
	lastStep           *int64
	failed             int
	lockedUntil        *time.Time
	mustChange         bool
	reenrolRequired    bool
	pendingEnc         []byte
	pendingKeyID       *string
	passwordHash       *string
	email              string
	roles              []string
	totpEnrolledAtNull bool
}

func (s *service) lockCreds(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (*adminCreds, error) {
	c := adminCreds{userID: userID}
	var enrolledAt *time.Time
	err := tx.QueryRow(ctx, `SELECT ac.totp_secret_enc, ac.pii_key_id, ac.totp_last_step, ac.totp_failed_attempts, ac.locked_until,
		       ac.must_change_password, ac.totp_reenrol_required, ac.totp_pending_enc, ac.totp_pending_key_id,
		       ac.password_hash, ac.totp_enrolled_at, u.email::text,
		       COALESCE((SELECT array_agg(role ORDER BY role) FROM user_roles r WHERE r.user_id = u.id AND r.revoked_at IS NULL), '{}')
		FROM admin_credentials ac JOIN users u ON u.id = ac.user_id
		WHERE ac.user_id = $1 FOR UPDATE OF ac`, userID).
		Scan(&c.secretEnc, &c.keyID, &c.lastStep, &c.failed, &c.lockedUntil, &c.mustChange, &c.reenrolRequired,
			&c.pendingEnc, &c.pendingKeyID, &c.passwordHash, &enrolledAt, &c.email, &c.roles)
	if err != nil {
		return nil, err
	}
	c.totpEnrolledAtNull = enrolledAt == nil
	return &c, nil
}

// checkTOTP validates code against the admin's active secret with the replay guard and returns
// the matched step. A wrong code returns auth.ErrTOTPInvalid.
func (s *service) checkTOTP(c *adminCreds, code string, now time.Time) (int64, error) {
	if len(c.secretEnc) == 0 || c.keyID == nil || s.deps.Fields == nil {
		return 0, auth.ErrTOTPInvalid
	}
	secret, err := s.deps.Fields.Decrypt(c.secretEnc, *c.keyID, adminTOTPAAD(c.userID))
	if err != nil {
		return 0, err
	}
	var last int64
	if c.lastStep != nil {
		last = *c.lastStep
	}
	return auth.ValidateTOTP(string(secret), code, now, last)
}

// secondFactorFailed counts a wrong TOTP or recovery code and locks the account after
// adminTOTPLockAfter in a row. It returns the error to show.
func (s *service) secondFactorFailed(ctx context.Context, tx pgx.Tx, c *adminCreds, now time.Time) (*apperr.Error, error) {
	failed := c.failed + 1
	if failed >= adminTOTPLockAfter {
		if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_failed_attempts = 0, locked_until = $2 WHERE user_id = $1`,
			c.userID, now.Add(adminLockFor)); err != nil {
			return nil, err
		}
		s.deps.Logger.WarnContext(ctx, "security.admin.mfa_locked", "user_id", c.userID)
		if err := s.recordAudit(ctx, tx, c.userID, c.roles, uuid.Nil, "admin.login.locked", adminaudit.OutcomeDenied, "MFA_FAILURES"); err != nil {
			return nil, err
		}
		return lockedFor(adminLockFor), nil
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_failed_attempts = $2 WHERE user_id = $1`, c.userID, failed); err != nil {
		return nil, err
	}
	return mfaInvalid(), nil
}

// AdminMFA completes admin login with a TOTP or a single-use recovery code and opens the session.
func (s *service) AdminMFA(ctx context.Context, in AdminMFAInput) (AdminSession, error) {
	hasTOTP, hasRC := in.TOTP != "", in.RecoveryCode != ""
	if hasTOTP == hasRC {
		return AdminSession{}, apperr.Validation(apperr.FieldError{Field: "totp", Code: "ONE_FACTOR_REQUIRED",
			Detail: "Send either a 6-digit code or a recovery code."})
	}
	if !strings.HasPrefix(in.MFAToken, "amfa_") {
		return AdminSession{}, apperr.Unauthenticated(apperr.CodeUnauthenticated, "Sign in again.")
	}
	now := s.deps.Clock.Now()
	type result struct {
		fail *apperr.Error
		sess AdminSession
	}
	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (result, error) {
		var challengeID, userID uuid.UUID
		var expiresAt time.Time
		var usedAt *time.Time
		err := tx.QueryRow(ctx, `SELECT id, user_id, expires_at, used_at FROM admin_mfa_challenges
			WHERE token_sha256 = $1 FOR UPDATE`, auth.HashToken(in.MFAToken)).Scan(&challengeID, &userID, &expiresAt, &usedAt)
		if db.IsNoRows(err) {
			return result{fail: apperr.Unauthenticated(apperr.CodeUnauthenticated, "Sign in again.")}, nil
		}
		if err != nil {
			return result{}, err
		}
		if usedAt != nil || !expiresAt.After(now) {
			return result{fail: apperr.Unauthenticated(apperr.CodeUnauthenticated, "That sign-in has expired. Sign in again.")}, nil
		}
		c, err := s.lockCreds(ctx, tx, userID)
		if err != nil {
			return result{}, err
		}
		if c.lockedUntil != nil && c.lockedUntil.After(now) {
			return result{fail: lockedFor(c.lockedUntil.Sub(now))}, nil
		}

		amr := []string{"pwd", "totp"}
		reenrol := c.reenrolRequired
		if hasTOTP {
			step, err := s.checkTOTP(c, in.TOTP, now)
			if errors.Is(err, auth.ErrTOTPInvalid) {
				fail, err := s.secondFactorFailed(ctx, tx, c, now)
				if err != nil {
					return result{}, err
				}
				if err := s.recordAudit(ctx, tx, userID, c.roles, uuid.Nil, "admin.login.mfa_failed", adminaudit.OutcomeDenied, "TOTP"); err != nil {
					return result{}, err
				}
				return result{fail: fail}, nil
			}
			if err != nil {
				return result{}, err
			}
			if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_last_step = $2, totp_failed_attempts = 0 WHERE user_id = $1`,
				userID, step); err != nil {
				return result{}, err
			}
		} else {
			amr = []string{"pwd", "rc"}
			tag, err := tx.Exec(ctx, `UPDATE admin_recovery_codes SET used_at = $3
				WHERE id = (SELECT id FROM admin_recovery_codes WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL
				            LIMIT 1 FOR UPDATE)`, userID, s.recoveryCodeHash(in.RecoveryCode), now)
			if err != nil {
				return result{}, err
			}
			if tag.RowsAffected() == 0 {
				fail, err := s.secondFactorFailed(ctx, tx, c, now)
				if err != nil {
					return result{}, err
				}
				if err := s.recordAudit(ctx, tx, userID, c.roles, uuid.Nil, "admin.login.mfa_failed", adminaudit.OutcomeDenied, "RECOVERY_CODE"); err != nil {
					return result{}, err
				}
				return result{fail: fail}, nil
			}
			// A used recovery code means the authenticator may be lost: enrol a new one (12 §3.2).
			reenrol = true
			if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_reenrol_required = true, totp_failed_attempts = 0
				WHERE user_id = $1`, userID); err != nil {
				return result{}, err
			}
			s.deps.Logger.WarnContext(ctx, "security.admin.recovery_code_used", "user_id", userID)
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_mfa_challenges SET used_at = $2 WHERE id = $1`, challengeID, now); err != nil {
			return result{}, err
		}
		tok, err := s.startSession(ctx, tx, sessionStart{UserID: userID, Audience: auth.AudienceAdmin, IP: in.IP,
			UserAgent: in.UserAgent, AMR: amr}, now)
		if err != nil {
			return result{}, err
		}
		if hasTOTP {
			// Signing in with a fresh TOTP counts as a step-up for the next few minutes.
			if _, err := tx.Exec(ctx, `UPDATE sessions SET step_up_at = $2 WHERE id = $1`, tok.Principal.SessionID, now); err != nil {
				return result{}, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET last_active_at = $2 WHERE id = $1`, userID, now); err != nil {
			return result{}, err
		}
		action := "admin.login.succeeded"
		if !hasTOTP {
			action = "admin.login.recovery_code_used"
		}
		if err := s.recordAudit(ctx, tx, userID, c.roles, tok.Principal.SessionID, action, adminaudit.OutcomeSuccess, ""); err != nil {
			return result{}, err
		}
		return result{sess: AdminSession{Tokens: tok, MustChangePassword: c.mustChange, TOTPReenrolRequired: reenrol}}, nil
	})
	if err != nil {
		return AdminSession{}, err
	}
	if out.fail != nil {
		return AdminSession{}, out.fail
	}
	return out.sess, nil
}

// ---- setup link -----------------------------------------------------------------------------

// TOTPEnrolment is a new authenticator secret to show once, as a QR code and as text.
type TOTPEnrolment struct {
	Email  string
	Secret string
	URI    string
}

func (s *service) newPendingTOTP(ctx context.Context, tx pgx.Tx, userID uuid.UUID, email string) (TOTPEnrolment, error) {
	if s.deps.Fields == nil {
		return TOTPEnrolment{}, apperr.Unavailable("", "Authenticator setup is not available right now.")
	}
	enrol, err := auth.NewTOTPSecret(adminTOTPIssuer, email)
	if err != nil {
		return TOTPEnrolment{}, err
	}
	sealed, keyID, err := s.deps.Fields.Encrypt([]byte(enrol.Secret), adminPendingTOTPAAD(userID))
	if err != nil {
		return TOTPEnrolment{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_pending_enc = $2, totp_pending_key_id = $3 WHERE user_id = $1`,
		userID, sealed, keyID); err != nil {
		return TOTPEnrolment{}, err
	}
	return TOTPEnrolment{Email: email, Secret: enrol.Secret, URI: enrol.URI}, nil
}

// confirmPendingTOTP checks code against the pending secret and, if it matches, makes it the
// active secret. It reports false for a wrong code.
func (s *service) confirmPendingTOTP(ctx context.Context, tx pgx.Tx, c *adminCreds, code string, now time.Time) (bool, error) {
	if len(c.pendingEnc) == 0 || c.pendingKeyID == nil || s.deps.Fields == nil {
		return false, nil
	}
	secret, err := s.deps.Fields.Decrypt(c.pendingEnc, *c.pendingKeyID, adminPendingTOTPAAD(c.userID))
	if err != nil {
		return false, err
	}
	step, err := auth.ValidateTOTP(string(secret), code, now, 0)
	if errors.Is(err, auth.ErrTOTPInvalid) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sealed, keyID, err := s.deps.Fields.Encrypt(secret, adminTOTPAAD(c.userID))
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE admin_credentials SET totp_secret_enc = $2, pii_key_id = $3, totp_enrolled_at = $4,
		totp_last_step = $5, totp_pending_enc = NULL, totp_pending_key_id = NULL, totp_reenrol_required = false,
		totp_failed_attempts = 0 WHERE user_id = $1`, c.userID, sealed, keyID, now, step)
	return err == nil, err
}

// replaceRecoveryCodes retires every unused code and issues a fresh set, returned once.
func (s *service) replaceRecoveryCodes(ctx context.Context, tx pgx.Tx, userID uuid.UUID, now time.Time) ([]string, error) {
	if _, err := tx.Exec(ctx, `UPDATE admin_recovery_codes SET used_at = $2 WHERE user_id = $1 AND used_at IS NULL`, userID, now); err != nil {
		return nil, err
	}
	codes := make([]string, adminRecoveryCodeCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
		if _, err := tx.Exec(ctx, `INSERT INTO admin_recovery_codes (id, user_id, code_hash, created_at) VALUES ($1, $2, $3, $4)`,
			s.deps.IDs.NewID(), userID, s.recoveryCodeHash(codes[i]), now); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

func (s *service) setupUser(ctx context.Context, q db.Querier, token string, now time.Time) (uuid.UUID, string, error) {
	if !strings.HasPrefix(token, "aset_") {
		return uuid.Nil, "", setupLinkInvalid()
	}
	var userID uuid.UUID
	var email string
	err := q.QueryRow(ctx, `SELECT u.id, u.email::text FROM admin_credentials ac JOIN users u ON u.id = ac.user_id
		WHERE ac.setup_token_sha256 = $1 AND ac.setup_token_expires_at > $2 AND u.status = 'ACTIVE'`,
		auth.HashToken(token), now).Scan(&userID, &email)
	if db.IsNoRows(err) {
		return uuid.Nil, "", setupLinkInvalid()
	}
	return userID, email, err
}

// StartAdminSetup opens a setup link: it returns the admin's email and a new authenticator secret
// to scan. Opening the link again replaces the secret.
func (s *service) StartAdminSetup(ctx context.Context, token string) (TOTPEnrolment, error) {
	now := s.deps.Clock.Now()
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (TOTPEnrolment, error) {
		userID, email, err := s.setupUser(ctx, tx, token, now)
		if err != nil {
			return TOTPEnrolment{}, err
		}
		return s.newPendingTOTP(ctx, tx, userID, email)
	})
}

// AdminSetupInput finishes a setup link.
type AdminSetupInput struct {
	Token, Password, TOTP string
}

// CompleteAdminSetup sets the admin's password, confirms their authenticator and returns their
// recovery codes. The setup link stops working and any existing session ends.
func (s *service) CompleteAdminSetup(ctx context.Context, in AdminSetupInput) ([]string, error) {
	now := s.deps.Clock.Now()
	userID, email, err := s.setupUser(ctx, s.deps.Pool, in.Token, now)
	if err != nil {
		return nil, err
	}
	password, err := checkAdminPassword(in.Password, email)
	if err != nil {
		return nil, err
	}
	hash, err := s.deps.Passwords.Hash(ctx, password)
	if err != nil {
		return nil, err
	}
	type result struct {
		fail  *apperr.Error
		codes []string
	}
	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (result, error) {
		// Re-check under the row lock so two tabs cannot both consume the link.
		if again, _, err := s.setupUser(ctx, tx, in.Token, now); err != nil {
			if e, ok := apperr.As(err); ok {
				return result{fail: e}, nil
			}
			return result{}, err
		} else if again != userID {
			return result{fail: setupLinkInvalid()}, nil
		}
		c, err := s.lockCreds(ctx, tx, userID)
		if err != nil {
			return result{}, err
		}
		ok, err := s.confirmPendingTOTP(ctx, tx, c, in.TOTP, now)
		if err != nil {
			return result{}, err
		}
		if !ok {
			return result{fail: apperr.Validation(apperr.FieldError{Field: "totp", Code: "TOTP_INVALID",
				Detail: "That code doesn't match. Check the time on your phone and try the newest code."})}, nil
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET password_hash = $2, password_changed_at = $3,
			must_change_password = false, setup_token_sha256 = NULL, setup_token_expires_at = NULL,
			locked_until = NULL, failed_attempts = 0 WHERE user_id = $1`, userID, hash, now); err != nil {
			return result{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = $2, revoke_reason = 'PASSWORD_CHANGED'
			WHERE user_id = $1 AND revoked_at IS NULL`, userID, now); err != nil {
			return result{}, err
		}
		codes, err := s.replaceRecoveryCodes(ctx, tx, userID, now)
		if err != nil {
			return result{}, err
		}
		if err := s.recordAudit(ctx, tx, userID, c.roles, uuid.Nil, "admin.setup.completed", adminaudit.OutcomeSuccess, ""); err != nil {
			return result{}, err
		}
		return result{codes: codes}, nil
	})
	if err != nil {
		return nil, err
	}
	if out.fail != nil {
		return nil, out.fail
	}
	return out.codes, nil
}

// ---- step-up, password change, authenticator re-enrolment -----------------------------------

// requireStepUp returns 401 STEP_UP_REQUIRED unless the session confirmed a TOTP in the last
// adminStepUpWindow. Sensitive admin actions call it inside their transaction.
func (s *service) requireStepUp(ctx context.Context, q db.Querier, sessionID uuid.UUID, now time.Time) error {
	var at *time.Time
	if err := q.QueryRow(ctx, `SELECT step_up_at FROM sessions WHERE id = $1`, sessionID).Scan(&at); err != nil {
		if db.IsNoRows(err) {
			return sessionEnded()
		}
		return err
	}
	if at == nil || now.Sub(*at) > adminStepUpWindow {
		return apperr.Unauthenticated(apperr.CodeStepUpRequired, "Confirm it's you with a code from your authenticator app.")
	}
	return nil
}

// RequireStepUp is requireStepUp for other modules' sensitive admin actions.
func (s *service) RequireStepUp(ctx context.Context, p *auth.Principal) error {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	return s.requireStepUp(ctx, s.deps.Pool, p.SessionID, s.deps.Clock.Now())
}

// AdminStepUp confirms a fresh TOTP for the current admin session.
func (s *service) AdminStepUp(ctx context.Context, p *auth.Principal, code string) (time.Time, error) {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return time.Time{}, apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	now := s.deps.Clock.Now()
	type result struct {
		fail *apperr.Error
		at   time.Time
	}
	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (result, error) {
		c, err := s.lockCreds(ctx, tx, p.UserID)
		if err != nil {
			return result{}, err
		}
		if c.lockedUntil != nil && c.lockedUntil.After(now) {
			return result{fail: lockedFor(c.lockedUntil.Sub(now))}, nil
		}
		step, err := s.checkTOTP(c, code, now)
		if errors.Is(err, auth.ErrTOTPInvalid) {
			fail, err := s.secondFactorFailed(ctx, tx, c, now)
			if err != nil {
				return result{}, err
			}
			if err := s.recordAudit(ctx, tx, p.UserID, c.roles, p.SessionID, "admin.step_up.failed", adminaudit.OutcomeDenied, ""); err != nil {
				return result{}, err
			}
			return result{fail: fail}, nil
		}
		if err != nil {
			return result{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET totp_last_step = $2, totp_failed_attempts = 0 WHERE user_id = $1`,
			p.UserID, step); err != nil {
			return result{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET step_up_at = $2 WHERE id = $1`, p.SessionID, now); err != nil {
			return result{}, err
		}
		return result{at: now.Add(adminStepUpWindow)}, nil
	})
	if err != nil {
		return time.Time{}, err
	}
	if out.fail != nil {
		return time.Time{}, out.fail
	}
	return out.at, nil
}

// ChangeAdminPassword replaces the admin's password after a recent step-up and signs out their
// other sessions.
func (s *service) ChangeAdminPassword(ctx context.Context, p *auth.Principal, current, next string) error {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	now := s.deps.Clock.Now()
	if err := s.requireStepUp(ctx, s.deps.Pool, p.SessionID, now); err != nil {
		return err
	}
	var hash *string
	var email string
	if err := s.deps.Pool.QueryRow(ctx, `SELECT ac.password_hash, u.email::text FROM admin_credentials ac
		JOIN users u ON u.id = ac.user_id WHERE ac.user_id = $1`, p.UserID).Scan(&hash, &email); err != nil {
		return err
	}
	if hash == nil {
		return apperr.Forbidden(apperr.CodeForbidden, "Finish setting up your account first.")
	}
	if _, err := s.deps.Passwords.Verify(ctx, *hash, normalisePassword(current)); err != nil {
		if errors.Is(err, auth.ErrPasswordMismatch) {
			if _, ferr := s.recordPasswordFailure(ctx, s.emailKey(normaliseEmail(email)), now); ferr != nil {
				return ferr
			}
			return apperr.Validation(apperr.FieldError{Field: "currentPassword", Code: "PASSWORD_INCORRECT",
				Detail: "Your current password is incorrect."})
		}
		return err
	}
	pw, err := checkAdminPassword(next, email)
	if err != nil {
		if e, ok := apperr.As(err); ok {
			for i := range e.Fields {
				e.Fields[i].Field = "newPassword"
			}
		}
		return err
	}
	if normalisePassword(current) == pw {
		return apperr.Validation(apperr.FieldError{Field: "newPassword", Code: "PASSWORD_UNCHANGED",
			Detail: "Choose a password you haven't used here."})
	}
	newHash, err := s.deps.Passwords.Hash(ctx, pw)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE admin_credentials SET password_hash = $2, password_changed_at = $3,
			must_change_password = false WHERE user_id = $1`, p.UserID, newHash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = $3, revoke_reason = 'PASSWORD_CHANGED'
			WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`, p.UserID, p.SessionID, now); err != nil {
			return err
		}
		return s.recordAudit(ctx, tx, p.UserID, rolesOf(p), p.SessionID, "admin.password.changed", adminaudit.OutcomeSuccess, "")
	})
}

// StartTOTPEnrolment issues a new authenticator secret for the signed-in admin. It needs a recent
// step-up, except right after a recovery-code sign-in, when re-enrolment is required.
func (s *service) StartTOTPEnrolment(ctx context.Context, p *auth.Principal) (TOTPEnrolment, error) {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return TOTPEnrolment{}, apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	now := s.deps.Clock.Now()
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (TOTPEnrolment, error) {
		c, err := s.lockCreds(ctx, tx, p.UserID)
		if err != nil {
			return TOTPEnrolment{}, err
		}
		if !c.reenrolRequired {
			if err := s.requireStepUp(ctx, tx, p.SessionID, now); err != nil {
				return TOTPEnrolment{}, err
			}
		}
		return s.newPendingTOTP(ctx, tx, p.UserID, c.email)
	})
}

// ConfirmTOTPEnrolment makes the pending authenticator active once its first code matches and
// returns a fresh set of recovery codes.
func (s *service) ConfirmTOTPEnrolment(ctx context.Context, p *auth.Principal, code string) ([]string, error) {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return nil, apperr.Forbidden(apperr.CodeForbidden, "Admins only.")
	}
	now := s.deps.Clock.Now()
	type result struct {
		fail  *apperr.Error
		codes []string
	}
	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (result, error) {
		c, err := s.lockCreds(ctx, tx, p.UserID)
		if err != nil {
			return result{}, err
		}
		if !c.reenrolRequired {
			if err := s.requireStepUp(ctx, tx, p.SessionID, now); err != nil {
				if e, ok := apperr.As(err); ok {
					return result{fail: e}, nil
				}
				return result{}, err
			}
		}
		if len(c.pendingEnc) == 0 {
			return result{fail: apperr.Conflict(apperr.CodeConflict, "Start authenticator setup first.")}, nil
		}
		ok, err := s.confirmPendingTOTP(ctx, tx, c, code, now)
		if err != nil {
			return result{}, err
		}
		if !ok {
			return result{fail: apperr.Validation(apperr.FieldError{Field: "totp", Code: "TOTP_INVALID",
				Detail: "That code doesn't match. Check the time on your phone and try the newest code."})}, nil
		}
		codes, err := s.replaceRecoveryCodes(ctx, tx, p.UserID, now)
		if err != nil {
			return result{}, err
		}
		if err := s.recordAudit(ctx, tx, p.UserID, c.roles, p.SessionID, "admin.totp.enrolled", adminaudit.OutcomeSuccess, ""); err != nil {
			return result{}, err
		}
		return result{codes: codes}, nil
	})
	if err != nil {
		return nil, err
	}
	if out.fail != nil {
		return nil, out.fail
	}
	return out.codes, nil
}

// ---- audit ----------------------------------------------------------------------------------

func rolesOf(p *auth.Principal) []string {
	out := make([]string, 0, len(p.Roles))
	for _, r := range p.Roles {
		out = append(out, string(r))
	}
	return out
}

// recordAudit appends a security audit entry inside tx. A missing audit module is a wiring bug
// in production but tolerated in unit tests that build the service alone.
func (s *service) recordAudit(ctx context.Context, tx pgx.Tx, userID uuid.UUID, roles []string, sessionID uuid.UUID,
	action string, outcome adminaudit.Outcome, reason string) error {
	audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return nil
	}
	return audit.Record(ctx, tx, adminaudit.Entry{
		OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: userID, ActorRoles: roles,
		SessionID: sessionID, RequestID: obs.RequestID(ctx), Action: action, ResourceType: "admin_user",
		ResourceID: userID, Outcome: outcome, Reason: reason, RetentionClass: adminaudit.RetentionSecurity1Y,
	})
}

// auditAdmin records an audit entry in its own transaction, for failures whose caller has no
// transaction. Errors are logged, not returned: the user-facing answer must not depend on it.
func (s *service) auditAdmin(ctx context.Context, userID uuid.UUID, roles []string, sessionID uuid.UUID,
	action string, outcome adminaudit.Outcome, reason string) {
	if err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		return s.recordAudit(ctx, tx, userID, roles, sessionID, action, outcome, reason)
	}); err != nil {
		s.deps.Logger.ErrorContext(ctx, "audit write failed", "action", action, "err", err)
	}
}
