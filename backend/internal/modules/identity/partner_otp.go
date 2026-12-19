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

// Partner agreement OTP (doc 05 §2, doc 11 §2.4): an applicant signs the partner agreement by
// confirming a fresh code sent to the phone they are signed in with. It shares the per-phone send
// budgets and the failed-verify lockout with login codes.

// agreementCooldown is the wait between agreement codes for one phone.
const agreementCooldown = 30 * time.Second

// StartAgreementOTP sends a PARTNER_AGREEMENT code to the signed-in member's phone.
func (s *service) StartAgreementOTP(ctx context.Context, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error) {
	if aud != auth.AudienceRestaurant && aud != auth.AudienceRider {
		return Challenge{}, apperr.Forbidden(apperr.CodeForbidden, "Agreement codes are only for partner apps.")
	}
	if s.sender == nil {
		return Challenge{}, apperr.Unavailable("", "Login codes are not available right now.")
	}
	now := s.deps.Clock.Now()
	var phone string
	err := s.deps.Pool.QueryRow(ctx, `SELECT phone_e164 FROM users WHERE id = $1 AND kind = 'MEMBER' AND status = 'ACTIVE'`,
		userID).Scan(&phone)
	if db.IsNoRows(err) {
		return Challenge{}, apperr.Forbidden(apperr.CodeAccountBlocked, "This account cannot sign agreements.")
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
		WHERE phone_e164 = $1 AND purpose = 'PARTNER_AGREEMENT'`, phone).Scan(&last); err != nil {
		return Challenge{}, err
	}
	if last != nil {
		if wait := last.Add(agreementCooldown).Sub(now); wait > 0 {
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

	code, err := newOTPCode()
	if err != nil {
		return Challenge{}, err
	}
	ch := Challenge{ID: s.deps.IDs.NewID(), ExpiresAt: now.Add(otpTTL), ResendAfterSeconds: int(agreementCooldown / time.Second),
		Channel: s.sender.Channel()}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET invalidated_at = $2
			WHERE phone_e164 = $1 AND purpose = 'PARTNER_AGREEMENT' AND verified_at IS NULL AND invalidated_at IS NULL`,
			phone, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO otp_challenges
			(id, phone_e164, purpose, audience, channel, code_hmac, max_attempts, expires_at, request_ip, created_at)
			VALUES ($1, $2, 'PARTNER_AGREEMENT', $3, $9, $4, $5, $6, $7::inet, $8)`,
			ch.ID, phone, string(aud), s.codeMAC(ch.ID, code), otpMaxAttempts, ch.ExpiresAt, nullIfEmpty(ip), now,
			s.sender.Channel())
		return err
	})
	if err != nil {
		return Challenge{}, err
	}
	if err := s.sender.SendOTP(ctx, phone, code, aud); err != nil {
		s.deps.Logger.ErrorContext(ctx, "agreement otp send failed", "challenge_id", ch.ID, "error", err.Error())
		return Challenge{}, apperr.Unavailable("", "We could not send the code. Please try again.")
	}
	return ch, nil
}

// ConfirmAgreementOTP checks and uses up a PARTNER_AGREEMENT code sent to the member's phone.
// It runs in its own transaction so a wrong attempt is counted even when the caller's change is
// later refused; callers check everything else first, then confirm, then apply the change.
func (s *service) ConfirmAgreementOTP(ctx context.Context, userID, challengeID uuid.UUID, code string) error {
	if !otpCodeRe.MatchString(code) {
		return apperr.Validation(apperr.FieldError{Field: "otpCode", Code: "INVALID_CODE", Detail: "Enter the 6-digit code."})
	}
	now := s.deps.Clock.Now()
	var outcome error
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var (
			phone, userPhone      string
			mac                   []byte
			attempts, maxAttempts int
			expiresAt             time.Time
			verified, invalidated *time.Time
		)
		err := tx.QueryRow(ctx, `SELECT c.phone_e164, coalesce(u.phone_e164, ''), c.code_hmac, c.attempts, c.max_attempts,
			       c.expires_at, c.verified_at, c.invalidated_at
			  FROM otp_challenges c JOIN users u ON u.id = $2
			 WHERE c.id = $1 AND c.purpose = 'PARTNER_AGREEMENT' FOR UPDATE OF c`, challengeID, userID).
			Scan(&phone, &userPhone, &mac, &attempts, &maxAttempts, &expiresAt, &verified, &invalidated)
		if db.IsNoRows(err) || (err == nil && phone != userPhone) {
			outcome = apperr.Unprocessable(apperr.CodeOTPInvalid, "That code is not correct.")
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case attempts >= maxAttempts:
			outcome = apperr.Unprocessable(apperr.CodeOTPAttemptsExceeded, "Too many wrong attempts. Request a new code.")
			return nil
		case verified != nil || invalidated != nil || !expiresAt.After(now):
			outcome = apperr.Unprocessable(apperr.CodeOTPExpired, "This code has expired. Request a new one.")
			return nil
		}
		if !auth.EqualMAC(mac, s.codeMAC(challengeID, code)) {
			attempts++
			if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET attempts = $2,
				invalidated_at = CASE WHEN $2 >= max_attempts THEN $3 ELSE invalidated_at END WHERE id = $1`,
				challengeID, attempts, now); err != nil {
				return err
			}
			if attempts >= maxAttempts {
				outcome = apperr.Unprocessable(apperr.CodeOTPAttemptsExceeded, "Too many wrong attempts. Request a new code.")
			} else {
				outcome = apperr.Unprocessable(apperr.CodeOTPInvalid, "That code is not correct.").With("attemptsLeft", maxAttempts-attempts)
			}
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE otp_challenges SET verified_at = $2 WHERE id = $1`, challengeID, now)
		return err
	})
	if err != nil {
		return err
	}
	return outcome
}

// GrantRestaurantRole gives a member an owner or staff role on a restaurant inside the caller's
// transaction (used when ops approve an application, doc 12 §2.3). An existing live grant is
// reused. It returns the user_roles id.
func (s *service) GrantRestaurantRole(ctx context.Context, tx pgx.Tx, userID, restaurantID uuid.UUID, role auth.Role, grantedBy uuid.UUID) (uuid.UUID, error) {
	if role != auth.RoleRestaurantOwner && role != auth.RoleRestaurantStaff {
		return uuid.Nil, apperr.Internal(nil)
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM user_roles
		WHERE user_id = $1 AND role = $2 AND restaurant_id = $3 AND revoked_at IS NULL`, userID, string(role), restaurantID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, err
	}
	id = s.deps.IDs.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, restaurant_id, granted_by, granted_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, userID, string(role), restaurantID, grantedBy, s.deps.Clock.Now())
	if db.IsCheckViolation(err) {
		// RIDER and RESTAURANT_* are mutually exclusive on one member (12 AUTH-D02).
		return uuid.Nil, apperr.Conflict(apperr.CodeConflict, "This person is a rider and cannot also run a restaurant.")
	}
	return id, err
}

// GrantRiderRole gives a member the RIDER role in a city (doc 12 §2.3). An existing live grant is
// reused. It returns the user_roles id.
func (s *service) GrantRiderRole(ctx context.Context, tx pgx.Tx, userID, cityID, grantedBy uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM user_roles
		WHERE user_id = $1 AND role = 'RIDER' AND city_id = $2 AND revoked_at IS NULL`, userID, cityID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, err
	}
	id = s.deps.IDs.NewID()
	_, err = tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, city_id, granted_by, granted_at)
		VALUES ($1, $2, 'RIDER', $3, $4, $5)`, id, userID, cityID, grantedBy, s.deps.Clock.Now())
	if db.IsCheckViolation(err) {
		// RIDER and RESTAURANT_* are mutually exclusive on one member (12 AUTH-D02).
		return uuid.Nil, apperr.Conflict(apperr.CodeConflict, "This person runs a restaurant and cannot also be a rider.")
	}
	return id, err
}

// RevokeRiderRole ends the member's live RIDER grants.
func (s *service) RevokeRiderRole(ctx context.Context, tx pgx.Tx, userID, revokedBy uuid.UUID, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE user_roles SET revoked_at = $3, revoked_by = $2, revoke_reason = $4
		WHERE user_id = $1 AND role = 'RIDER' AND revoked_at IS NULL`, userID, revokedBy, s.deps.Clock.Now(), reason)
	return err
}
