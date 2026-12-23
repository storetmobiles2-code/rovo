package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// OTP policy (doc 12 §2.2, AUTH-D07).
const (
	otpTTL            = 5 * time.Minute
	otpMaxAttempts    = 5
	otpSendsPerHour   = 5
	otpSendsPerDay    = 10
	otpIPSendsPer10m  = 5 * otpIPSoftPer10m // hard limit; the soft limit asks for the bot challenge
	otpFailsPerHour   = 10
	otpResendLookback = 15 * time.Minute
)

// otpResendCooldowns is the wait before the 2nd, 3rd, 4th and later sends to one phone.
var otpResendCooldowns = []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second, 300 * time.Second}

// indiaMobileRe is E.164 +91 with a 10-digit mobile starting 6–9 (no international numbers in V1).
var indiaMobileRe = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)

var otpCodeRe = regexp.MustCompile(`^[0-9]{6}$`)

// Answers to a code that is not accepted.
var (
	errCodeWrong        = apperr.Unprocessable(apperr.CodeOTPInvalid, "That code is not correct.")
	errAttemptsExceeded = apperr.Unprocessable(apperr.CodeOTPAttemptsExceeded, "Too many wrong attempts. Request a new code.")
	errCodeExpired      = apperr.Unprocessable(apperr.CodeOTPExpired, "This code has expired. Request a new one.")
)

// memberAudience reports whether aud is an app that members sign in to by OTP.
func memberAudience(aud auth.Audience) bool {
	return aud == auth.AudienceCustomer || aud == auth.AudienceRestaurant || aud == auth.AudienceRider
}

func (s *service) phoneBucket(prefix, phone string) string {
	return prefix + hex.EncodeToString(auth.MAC(s.limKey, []byte(phone))[:16])
}

func (s *service) codeMAC(challengeID uuid.UUID, code string) []byte {
	return auth.MAC(s.otpKey, challengeID[:], []byte(code))
}

func newOTPCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func cooldownFor(priorSends int) time.Duration {
	if priorSends <= 0 {
		return 0
	}
	return otpResendCooldowns[min(priorSends, len(otpResendCooldowns))-1]
}

// StartOTP creates a challenge and sends the code. The response is the same whether or not an
// account exists for the phone (no enumeration); blocked accounts are refused only at verify.
func (s *service) StartOTP(ctx context.Context, in StartOTPInput) (Challenge, error) {
	if !memberAudience(in.Audience) {
		return Challenge{}, apperr.Forbidden(apperr.CodeForbidden, "OTP sign-in is not available on this app.")
	}
	if !indiaMobileRe.MatchString(in.Phone) {
		return Challenge{}, apperr.Validation(apperr.FieldError{Field: "phone", Code: "INVALID_PHONE",
			Detail: "Enter a 10-digit Indian mobile number."})
	}
	if s.sender == nil {
		return Challenge{}, apperr.Unavailable("", "Login codes are not available right now.")
	}
	in.DeviceInstallID = strings.TrimSpace(in.DeviceInstallID)
	if len(in.DeviceInstallID) > 100 {
		in.DeviceInstallID = ""
	}
	now := s.deps.Clock.Now()

	// A phone locked after too many wrong codes gets no new code until the lock ends.
	if until, err := s.phoneLockedUntil(ctx, s.deps.Pool, in.Phone, now); err != nil {
		return Challenge{}, err
	} else if !until.IsZero() {
		return Challenge{}, lockedError(until, now)
	}

	// Resend cooldown: escalates with the number of recent sends to this phone.
	var prior int
	var last *time.Time
	if err := s.deps.Pool.QueryRow(ctx, `SELECT count(*), max(created_at) FROM otp_challenges
		WHERE phone_e164 = $1 AND purpose = 'LOGIN' AND created_at > $2`,
		in.Phone, now.Add(-otpResendLookback)).Scan(&prior, &last); err != nil {
		return Challenge{}, err
	}
	if last != nil {
		if wait := last.Add(cooldownFor(prior)).Sub(now); wait > 0 {
			return Challenge{}, apperr.TooManyRequests(apperr.CodeOTPResendTooSoon, int(wait.Seconds())+1)
		}
	}

	// Risk-based bot challenge (RV-034): only when a risk signal fires.
	risk, err := s.assessOTPRisk(ctx, in, prior, now)
	if err != nil {
		return Challenge{}, err
	}
	failOpen := false
	if risk.signal != "" {
		if failOpen, err = s.checkBotChallenge(ctx, in, risk); err != nil {
			return Challenge{}, err
		}
	}

	// Send budgets. The limiter is durable and shared across replicas (R21). IP and subnet limits
	// are hard at 5× the soft limit, or at the soft limit in strict mode.
	type budget struct {
		key    string
		limit  int
		window time.Duration
	}
	ipPer10m, ipPerDay, netPerDay := otpIPSendsPer10m, otpIPHardPerDay, otpSubnetHardPerDay
	if risk.strict {
		ipPer10m, ipPerDay, netPerDay = otpIPSoftPer10m, otpIPSoftPerDay, otpSubnetSoftPerDay
	}
	budgets := []budget{
		{s.phoneBucket("otp:send:h:", in.Phone), otpSendsPerHour, time.Hour},
		{s.phoneBucket("otp:send:d:", in.Phone), otpSendsPerDay, 24 * time.Hour},
	}
	if failOpen {
		budgets = append(budgets, budget{s.phoneBucket("otp:send:fo:", in.Phone), otpFailOpenPer10m, 10 * time.Minute})
	}
	if in.IP != "" {
		budgets = append(budgets,
			budget{s.bucket("otp:send:ip10m:", in.IP), ipPer10m, 10 * time.Minute},
			budget{s.bucket("otp:send:ipd:", in.IP), ipPerDay, 24 * time.Hour})
		if sn := subnetOf(in.IP); sn != "" {
			budgets = append(budgets, budget{s.bucket("otp:send:net:", sn), netPerDay, 24 * time.Hour})
		}
	}
	for _, b := range budgets {
		d, err := s.deps.RateLimit.Allow(ctx, b.key, b.limit, b.window)
		if err != nil {
			return Challenge{}, err // fail closed: OTP sends cost money
		}
		if !d.Allowed {
			return Challenge{}, apperr.TooManyRequests(apperr.CodeRateLimited, int(d.RetryAfter.Seconds())+1)
		}
	}
	if in.DeviceInstallID != "" {
		// Counted only to feed the new-device velocity signal; never a hard limit (the id is clearable).
		if _, err := s.deps.RateLimit.Allow(ctx, s.bucket("otp:send:dev:", in.DeviceInstallID), otpDeviceSoftPerHour, time.Hour); err != nil {
			return Challenge{}, err
		}
	}

	// A store reviewer's number gets its configured code and no message (review.go). Every limit
	// above has already applied to it.
	code, review := s.reviewCode(in.Phone, in.Audience)
	if !review {
		if code, err = newOTPCode(); err != nil {
			return Challenge{}, err
		}
	}
	ch := Challenge{ID: s.deps.IDs.NewID(), ExpiresAt: now.Add(otpTTL), ResendAfterSeconds: int(cooldownFor(prior+1) / time.Second),
		Channel: s.sender.Channel()}
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		// Each new challenge invalidates earlier live ones for the phone.
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET invalidated_at = $2
			WHERE phone_e164 = $1 AND purpose = 'LOGIN' AND verified_at IS NULL AND invalidated_at IS NULL`,
			in.Phone, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO otp_challenges
			(id, phone_e164, purpose, audience, channel, code_hmac, max_attempts, resend_count, expires_at, request_ip, created_at, provider)
			VALUES ($1, $2, 'LOGIN', $3, $10, $4, $5, $6, $7, $8::inet, $9, $11)`,
			ch.ID, in.Phone, string(in.Audience), s.codeMAC(ch.ID, code), otpMaxAttempts, min(prior, 32767),
			ch.ExpiresAt, nullIfEmpty(in.IP), now, s.sender.Channel(), reviewProvider(review))
		return err
	})
	if err != nil {
		return Challenge{}, err
	}
	if review {
		s.deps.Logger.WarnContext(ctx, "store review sign-in requested", "log.stream", "security", "challenge_id", ch.ID)
		return ch, nil
	}
	if err := s.sender.SendOTP(ctx, in.Phone, code, in.Audience); err != nil {
		s.deps.Logger.ErrorContext(ctx, "otp send failed", "challenge_id", ch.ID, "error", err.Error())
		return Challenge{}, apperr.Unavailable("", "We could not send the code. Please try again.")
	}
	s.metrics.sent.WithLabelValues(string(in.Audience)).Inc()
	return ch, nil
}

// otpOutcome carries a business failure out of the verify transaction so the attempt counter
// commits instead of rolling back with the error.
type otpOutcome struct {
	fail *apperr.Error
	tok  Tokens
	// lockNotice asks for the lock SMS after the transaction commits.
	lockNotice  bool
	phone       string
	lockedUntil time.Time
}

// VerifyOTP checks the code and, on success, creates or reuses the member and starts a session.
func (s *service) VerifyOTP(ctx context.Context, in VerifyOTPInput) (Tokens, error) {
	if !memberAudience(in.Audience) {
		return Tokens{}, apperr.Forbidden(apperr.CodeForbidden, "OTP sign-in is not available on this app.")
	}
	if !otpCodeRe.MatchString(in.Code) {
		return Tokens{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Detail: "Enter the 6-digit code."})
	}
	in.DeviceInstallID = strings.TrimSpace(in.DeviceInstallID)
	if in.DeviceInstallID == "" || len(in.DeviceInstallID) > 100 {
		return Tokens{}, apperr.Validation(apperr.FieldError{Field: "deviceInstallId", Code: "REQUIRED", Detail: "1 to 100 characters"})
	}
	now := s.deps.Clock.Now()

	out, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (otpOutcome, error) {
		var (
			phone, audience         string
			mac                     []byte
			attempts, maxAttempts   int
			expiresAt               time.Time
			verifiedAt, invalidated *time.Time
			provider                *string
		)
		err := tx.QueryRow(ctx, `SELECT phone_e164, audience, code_hmac, attempts, max_attempts, expires_at, verified_at, invalidated_at, provider
			FROM otp_challenges WHERE id = $1 AND purpose = 'LOGIN' FOR UPDATE`, in.ChallengeID).
			Scan(&phone, &audience, &mac, &attempts, &maxAttempts, &expiresAt, &verifiedAt, &invalidated, &provider)
		if db.IsNoRows(err) || (err == nil && audience != string(in.Audience)) {
			return otpOutcome{fail: errCodeWrong}, nil
		}
		if err != nil {
			return otpOutcome{}, err
		}
		switch {
		case attempts >= maxAttempts:
			return otpOutcome{fail: errAttemptsExceeded}, nil
		case verifiedAt != nil || invalidated != nil || !expiresAt.After(now):
			return otpOutcome{fail: errCodeExpired}, nil
		}
		if until, err := s.phoneLockedUntil(ctx, tx, phone, now); err != nil {
			return otpOutcome{}, err
		} else if !until.IsZero() {
			return otpOutcome{fail: lockedError(until, now)}, nil
		}

		if !auth.EqualMAC(mac, s.codeMAC(in.ChallengeID, in.Code)) {
			return s.wrongCode(ctx, tx, wrongCode{challengeID: in.ChallengeID, phone: phone, audience: audience,
				attempts: attempts, maxAttempts: maxAttempts}, now)
		}
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET verified_at = $2 WHERE id = $1`, in.ChallengeID, now); err != nil {
			return otpOutcome{}, err
		}

		review := isReview(provider)
		if review && !s.reviewAllowed(phone, in.Audience) {
			// The number left the configuration after the code was asked for.
			return otpOutcome{fail: errCodeExpired}, nil
		}
		userID, isNew, fail, err := s.findOrCreateMember(ctx, tx, phone, in.Audience, now)
		if err != nil || fail != nil {
			return otpOutcome{fail: fail}, err
		}
		amr := []string{"otp"}
		if review {
			if fail, err := s.openReview(ctx, tx, reviewLogin{userID: userID, isNew: isNew, ip: in.IP}, now); err != nil || fail != nil {
				return otpOutcome{fail: fail}, err
			}
			amr = append(amr, amrReview)
		}
		tok, err := s.startSession(ctx, tx, sessionStart{UserID: userID, Audience: in.Audience,
			DeviceInstallID: in.DeviceInstallID, IP: in.IP, UserAgent: in.UserAgent, AMR: amr}, now)
		if err != nil {
			return otpOutcome{}, err
		}
		tok.IsNewUser = isNew
		return otpOutcome{tok: tok}, nil
	})
	if err != nil {
		return Tokens{}, err
	}
	s.sendLockNotice(ctx, out, in.Audience)
	if out.fail != nil {
		return Tokens{}, out.fail
	}
	s.metrics.verified.WithLabelValues(string(in.Audience)).Inc()
	return out.tok, nil
}

// wrongCode is one failed check of a challenge.
type wrongCode struct {
	challengeID           uuid.UUID
	phone, audience       string
	attempts, maxAttempts int // before this one
}

// wrongCode counts a wrong code against the challenge and against the phone, and locks the phone
// after too many (doc 12 §2.2). Every kind of code goes through here, so an attacker cannot use
// one kind to get more guesses than another allows. The caller commits tx to keep the count.
func (s *service) wrongCode(ctx context.Context, tx pgx.Tx, w wrongCode, now time.Time) (otpOutcome, error) {
	attempts := w.attempts + 1
	s.metrics.verifyFailed.WithLabelValues(w.audience).Inc()
	if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET attempts = $2,
		invalidated_at = CASE WHEN $2 >= max_attempts THEN $3 ELSE invalidated_at END WHERE id = $1`,
		w.challengeID, attempts, now); err != nil {
		return otpOutcome{}, err
	}
	// Failed verifies per phone: 10/hour or 20/day lock the phone's codes for 1 h.
	hour, err := s.deps.RateLimit.Allow(ctx, s.phoneBucket("otp:fail:h:", w.phone), otpFailsPerHour, time.Hour)
	if err != nil {
		return otpOutcome{}, err
	}
	day, err := s.deps.RateLimit.Allow(ctx, s.phoneBucket("otp:fail:d:", w.phone), otpFailsPerDay, 24*time.Hour)
	if err != nil {
		return otpOutcome{}, err
	}
	if hour.Remaining == 0 || day.Remaining == 0 {
		notify, err := s.lockPhone(ctx, tx, w.phone, now)
		if err != nil {
			return otpOutcome{}, err
		}
		// The lock also kills the live challenge, so a new code is needed after it ends.
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET invalidated_at = $2 WHERE id = $1 AND invalidated_at IS NULL`,
			w.challengeID, now); err != nil {
			return otpOutcome{}, err
		}
		s.metrics.locks.Inc()
		s.deps.Logger.WarnContext(ctx, "otp login locked after repeated wrong codes", "log.stream", "security",
			"challenge_id", w.challengeID)
		return otpOutcome{fail: lockedError(now.Add(otpLockFor), now), lockNotice: notify, phone: w.phone,
			lockedUntil: now.Add(otpLockFor)}, nil
	}
	if attempts >= w.maxAttempts {
		return otpOutcome{fail: errAttemptsExceeded}, nil
	}
	return otpOutcome{fail: errCodeWrong.With("attemptsLeft", w.maxAttempts-attempts)}, nil
}

// sendLockNotice tells the phone's owner about a new lock, after the transaction committed.
func (s *service) sendLockNotice(ctx context.Context, out otpOutcome, aud auth.Audience) {
	if !out.lockNotice || s.sender == nil {
		return
	}
	if err := s.sender.SendOTPLockNotice(ctx, out.phone, aud, out.lockedUntil); err != nil {
		s.deps.Logger.ErrorContext(ctx, "otp lock notice failed", "error", err.Error())
	}
}

// findOrCreateMember resolves the member for a verified phone, creating the account on first
// login. On the customer app it also ensures the CUSTOMER role and profile; partner apps grant no
// role here (roles come from KYC approval, doc 12 §2.3).
func (s *service) findOrCreateMember(ctx context.Context, tx pgx.Tx, phone string, aud auth.Audience, now time.Time) (uuid.UUID, bool, *apperr.Error, error) {
	var (
		id     uuid.UUID
		status string
		isNew  bool
	)
	err := tx.QueryRow(ctx, `SELECT id, status FROM users
		WHERE phone_e164 = $1 AND kind = 'MEMBER' AND status NOT IN ('DETACHED','ANONYMIZED') FOR UPDATE`, phone).
		Scan(&id, &status)
	switch {
	case db.IsNoRows(err):
		id, status, isNew = s.deps.IDs.NewID(), "ACTIVE", true
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, kind, phone_e164, phone_verified_at, status, last_active_at)
			VALUES ($1, 'MEMBER', $2, $3, 'ACTIVE', $3)`, id, phone, now); err != nil {
			return uuid.Nil, false, nil, err
		}
	case err != nil:
		return uuid.Nil, false, nil, err
	}
	if status != "ACTIVE" {
		return uuid.Nil, false, apperr.Forbidden(apperr.CodeAccountBlocked, "This account is not available. Contact support."), nil
	}
	if !isNew {
		if _, err := tx.Exec(ctx, `UPDATE users SET last_active_at = $2, phone_verified_at = COALESCE(phone_verified_at, $2)
			WHERE id = $1`, id, now); err != nil {
			return uuid.Nil, false, nil, err
		}
	}
	if aud == auth.AudienceCustomer {
		if _, err := tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, granted_at)
			SELECT $1, $2, 'CUSTOMER', $3 WHERE NOT EXISTS
			  (SELECT 1 FROM user_roles WHERE user_id = $2 AND role = 'CUSTOMER' AND revoked_at IS NULL)`,
			s.deps.IDs.NewID(), id, now); err != nil {
			return uuid.Nil, false, nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_profiles (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
			return uuid.Nil, false, nil, err
		}
	}
	return id, isNew, nil, nil
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
