package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// Codes a signed-in member confirms something with: the partner agreement (doc 05 §2, doc 11
// §2.4) and deleting the account (CUS-AUTH-007). They go to the phone the member signed in with
// and share the per-phone send budgets and the wrong-code lockout with login codes.
const (
	purposeAgreement = "PARTNER_AGREEMENT"
	purposeDeletion  = "ACCOUNT_DELETION"
)

// memberCodeCooldown is the wait between two such codes for one phone and purpose.
const memberCodeCooldown = 30 * time.Second

// StartAgreementOTP sends a PARTNER_AGREEMENT code to the signed-in member's phone.
func (s *service) StartAgreementOTP(ctx context.Context, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error) {
	if aud != auth.AudienceRestaurant && aud != auth.AudienceRider {
		return Challenge{}, apperr.Forbidden(apperr.CodeForbidden, "Agreement codes are only for partner apps.")
	}
	return s.startMemberOTP(ctx, purposeAgreement, userID, aud, ip)
}

// ConfirmAgreementOTP checks and uses up a PARTNER_AGREEMENT code sent to the member's phone.
// It runs in its own transaction so a wrong attempt is counted even when the caller's change is
// later refused; callers check everything else first, then confirm, then apply the change.
func (s *service) ConfirmAgreementOTP(ctx context.Context, userID, challengeID uuid.UUID, code string) error {
	if !otpCodeRe.MatchString(code) {
		return apperr.Validation(apperr.FieldError{Field: "otpCode", Code: "INVALID_CODE", Detail: "Enter the 6-digit code."})
	}
	var phone string
	err := s.deps.Pool.QueryRow(ctx, `SELECT coalesce(phone_e164, '') FROM users WHERE id = $1`, userID).Scan(&phone)
	if db.IsNoRows(err) {
		return errCodeWrong
	}
	if err != nil {
		return err
	}
	check, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (CodeCheck, error) {
		return s.checkMemberOTP(ctx, tx, purposeAgreement, phone, challengeID, code)
	})
	if err != nil {
		return err
	}
	return check.Finish(ctx)
}

// StartDeletionOTP sends an ACCOUNT_DELETION code to the signed-in member's phone.
func (s *service) StartDeletionOTP(ctx context.Context, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error) {
	if !memberAudience(aud) {
		return Challenge{}, apperr.Forbidden(apperr.CodeForbidden, "This account cannot be deleted here.")
	}
	return s.startMemberOTP(ctx, purposeDeletion, userID, aud, ip)
}

// CheckDeletionOTP checks and uses up an ACCOUNT_DELETION code inside the caller's transaction.
// When the check fails the caller must still commit, so the attempt counts, and then return
// Finish's error.
func (s *service) CheckDeletionOTP(ctx context.Context, tx pgx.Tx, phone string, challengeID uuid.UUID, code string) (CodeCheck, error) {
	return s.checkMemberOTP(ctx, tx, purposeDeletion, phone, challengeID, code)
}

// CodeCheck is the outcome of checking a code inside a caller's transaction.
type CodeCheck struct {
	out    otpOutcome
	aud    auth.Audience
	notify func(context.Context, otpOutcome, auth.Audience)
}

// OK reports whether the code was right.
func (c CodeCheck) OK() bool { return c.out.fail == nil }

// Finish is called after the caller's transaction committed: it sends the lock notice when this
// attempt locked the phone, and returns the refusal, or nil when the code was right.
func (c CodeCheck) Finish(ctx context.Context) error {
	if c.out.fail == nil {
		return nil
	}
	if c.notify != nil {
		c.notify(ctx, c.out, c.aud)
	}
	return c.out.fail
}

func (s *service) startMemberOTP(ctx context.Context, purpose string, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error) {
	if s.sender == nil {
		return Challenge{}, apperr.Unavailable("", "Login codes are not available right now.")
	}
	now := s.deps.Clock.Now()
	var phone string
	err := s.deps.Pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1 AND kind = 'MEMBER' AND status = 'ACTIVE'`,
		userID).Scan(&phone)
	if db.IsNoRows(err) {
		return Challenge{}, apperr.Forbidden(apperr.CodeAccountBlocked, "This account is not available. Contact support.")
	}
	if err != nil {
		return Challenge{}, err
	}
	if until, err := s.phoneLockedUntil(ctx, s.deps.Pool, phone, now); err != nil {
		return Challenge{}, err
	} else if !until.IsZero() {
		return Challenge{}, lockedError(until, now)
	}
	var last *time.Time
	if err := s.deps.Pool.QueryRow(ctx, `SELECT max(created_at) FROM otp_challenges
		WHERE phone_e164 = $1 AND purpose = $2`, phone, purpose).Scan(&last); err != nil {
		return Challenge{}, err
	}
	if last != nil {
		if wait := last.Add(memberCodeCooldown).Sub(now); wait > 0 {
			return Challenge{}, apperr.TooManyRequests(apperr.CodeOTPResendTooSoon, int(wait.Seconds())+1)
		}
	}
	for _, b := range []struct {
		key    string
		limit  int
		window time.Duration
	}{
		{s.phoneBucket("otp:send:h:", phone), otpSendsPerHour, time.Hour},
		{s.phoneBucket("otp:send:d:", phone), otpSendsPerDay, 24 * time.Hour},
	} {
		d, err := s.deps.RateLimit.Allow(ctx, b.key, b.limit, b.window)
		if err != nil {
			return Challenge{}, err
		}
		if !d.Allowed {
			return Challenge{}, apperr.TooManyRequests(apperr.CodeRateLimited, int(d.RetryAfter.Seconds())+1)
		}
	}

	// A store reviewer deletes the review account with the same configured code (review.go).
	code, review := s.reviewCode(phone, aud)
	if !review {
		if code, err = newOTPCode(); err != nil {
			return Challenge{}, err
		}
	}
	ch := Challenge{ID: s.deps.IDs.NewID(), ExpiresAt: now.Add(otpTTL), ResendAfterSeconds: int(memberCodeCooldown / time.Second),
		Channel: s.sender.Channel()}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET invalidated_at = $2
			WHERE phone_e164 = $1 AND purpose = $3 AND verified_at IS NULL AND invalidated_at IS NULL`,
			phone, now, purpose); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO otp_challenges
			(id, phone_e164, purpose, audience, channel, code_hmac, max_attempts, expires_at, request_ip, created_at, provider)
			VALUES ($1, $2, $10, $3, $9, $4, $5, $6, $7::inet, $8, $11)`,
			ch.ID, phone, string(aud), s.codeMAC(ch.ID, code), otpMaxAttempts, ch.ExpiresAt, nullIfEmpty(ip), now,
			s.sender.Channel(), purpose, reviewProvider(review))
		return err
	})
	if err != nil {
		return Challenge{}, err
	}
	if review {
		return ch, nil
	}
	if err := s.sender.SendOTP(ctx, phone, code, aud); err != nil {
		s.deps.Logger.ErrorContext(ctx, "member otp send failed", "purpose", purpose, "challenge_id", ch.ID, "error", err.Error())
		return Challenge{}, apperr.Unavailable("", "We could not send the code. Please try again.")
	}
	return ch, nil
}

func (s *service) checkMemberOTP(ctx context.Context, tx pgx.Tx, purpose, userPhone string, challengeID uuid.UUID, code string) (CodeCheck, error) {
	now := s.deps.Clock.Now()
	fail := func(e *apperr.Error) (CodeCheck, error) { return CodeCheck{out: otpOutcome{fail: e}}, nil }
	var (
		phone, audience       string
		mac                   []byte
		attempts, maxAttempts int
		expiresAt             time.Time
		verified, invalidated *time.Time
		provider              *string
	)
	err := tx.QueryRow(ctx, `SELECT phone_e164, audience, code_hmac, attempts, max_attempts, expires_at, verified_at,
		       invalidated_at, provider
		  FROM otp_challenges WHERE id = $1 AND purpose = $2 FOR UPDATE`, challengeID, purpose).
		Scan(&phone, &audience, &mac, &attempts, &maxAttempts, &expiresAt, &verified, &invalidated, &provider)
	if db.IsNoRows(err) || (err == nil && (phone == "" || phone != userPhone)) {
		return fail(errCodeWrong)
	}
	if err != nil {
		return CodeCheck{}, err
	}
	aud := auth.Audience(audience)
	switch {
	case attempts >= maxAttempts:
		return fail(errAttemptsExceeded)
	case verified != nil || invalidated != nil || !expiresAt.After(now):
		return fail(errCodeExpired)
	case isReview(provider) && !s.reviewAllowed(phone, aud):
		return fail(errCodeExpired)
	}
	if until, err := s.phoneLockedUntil(ctx, tx, phone, now); err != nil {
		return CodeCheck{}, err
	} else if !until.IsZero() {
		return fail(lockedError(until, now))
	}
	if !auth.EqualMAC(mac, s.codeMAC(challengeID, code)) {
		out, err := s.wrongCode(ctx, tx, wrongCode{challengeID: challengeID, phone: phone, audience: audience,
			attempts: attempts, maxAttempts: maxAttempts}, now)
		return CodeCheck{out: out, aud: aud, notify: s.sendLockNotice}, err
	}
	_, err = tx.Exec(ctx, `UPDATE otp_challenges SET verified_at = $2 WHERE id = $1`, challengeID, now)
	return CodeCheck{}, err
}
