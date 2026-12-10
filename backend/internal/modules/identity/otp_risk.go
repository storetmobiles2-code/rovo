package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// OTP abuse limits (doc 12 §2.2, E02-S03). The bot challenge is risk-based (RV-034): it is asked
// for only when a risk signal fires. IP limits escalate to a challenge rather than block, except at
// 5× the soft limit, because Indian mobile networks put many users behind one CGNAT address.
const (
	otpIPSoftPer10m      = 20
	otpIPSoftPerDay      = 100
	otpIPHardPerDay      = 5 * otpIPSoftPerDay
	otpSubnetSoftPerDay  = 300
	otpSubnetHardPerDay  = 5 * otpSubnetSoftPerDay
	otpDeviceSoftPerHour = 5
	otpFailsPerDay       = 20
	otpLockFor           = time.Hour
	otpLockNoticeEvery   = 24 * time.Hour
	otpFailOpenPer10m    = 1
	otpKnownDeviceWindow = 90 * 24 * time.Hour
	captchaReplayWindow  = 15 * time.Minute
)

// Risk signals, used as the metric label for the first one that fired.
const (
	signalStrict         = "strict_mode"
	signalIPSoft         = "ip_soft_limit"
	signalSubnetSoft     = "subnet_soft_limit"
	signalDeviceVelocity = "new_device_velocity"
)

// otpRisk is the outcome of the risk check for one OTP request.
type otpRisk struct {
	strict bool
	// signal is the first risk signal that fired; empty when no challenge is needed.
	signal string
	// knownForPhone: the device had a recent, non-revoked-for-cause session for this phone. Only
	// such devices may pass when the challenge provider is down (fail open, 1 send per 10 min).
	knownForPhone bool
}

// bucket names a rate-limit bucket by an HMAC of v, so keys never hold raw phones or IPs.
func (s *service) bucket(prefix, v string) string {
	return prefix + hex.EncodeToString(auth.MAC(s.limKey, []byte(v))[:16])
}

// subnetOf returns the /24 (IPv4) or /48 (IPv6) network of ip, or "" when ip does not parse.
func subnetOf(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	bits := 48
	if addr.Is4() {
		bits = 24
	}
	p, err := addr.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}

// strictMode reports whether global strict mode is on (ops override or the SMS budget breaker).
func (s *service) strictMode(ctx context.Context) (bool, error) {
	if s.deps.Config != nil && s.deps.Config.OTPStrictMode {
		return true, nil
	}
	mode, err := s.breakerMode(ctx)
	return mode == breakerStrict, err
}

// deviceHistory reports whether the device install id has a recent session at all, and one for
// the account with this phone. Sessions revoked for cause (token reuse, admin, block, device
// revoked) do not count.
func (s *service) deviceHistory(ctx context.Context, installID, phone string, now time.Time) (known, knownForPhone bool, err error) {
	if installID == "" {
		return false, false, nil
	}
	err = s.deps.Pool.QueryRow(ctx, `SELECT
		  EXISTS (SELECT 1 FROM sessions s WHERE s.device_id = d.id AND s.created_at > $2
		            AND (s.revoke_reason IS NULL OR s.revoke_reason NOT IN ('REFRESH_REUSE','ADMIN_REVOKED','USER_BLOCKED','DEVICE_REVOKED'))),
		  EXISTS (SELECT 1 FROM sessions s JOIN users u ON u.id = s.user_id
		          WHERE s.device_id = d.id AND s.created_at > $2 AND u.phone_e164 = $3
		            AND (s.revoke_reason IS NULL OR s.revoke_reason NOT IN ('REFRESH_REUSE','ADMIN_REVOKED','USER_BLOCKED','DEVICE_REVOKED')))
		FROM devices d WHERE d.install_id = $1`, installID, now.Add(-otpKnownDeviceWindow), phone).Scan(&known, &knownForPhone)
	if db.IsNoRows(err) {
		return false, false, nil
	}
	return known, knownForPhone, err
}

// assessOTPRisk evaluates the risk signals for a request (doc 12 §2.2): global strict mode, the
// soft per-IP and per-subnet limits, and a new device sending at high velocity. priorSends is the
// number of sends to this phone in the resend lookback.
func (s *service) assessOTPRisk(ctx context.Context, in StartOTPInput, priorSends int, now time.Time) (otpRisk, error) {
	var r otpRisk
	var err error
	if r.strict, err = s.strictMode(ctx); err != nil {
		return r, err
	}
	known, knownForPhone, err := s.deviceHistory(ctx, in.DeviceInstallID, in.Phone, now)
	if err != nil {
		return r, err
	}
	r.knownForPhone = knownForPhone

	peek := func(key string, window time.Duration) (int, error) { return s.deps.RateLimit.Peek(ctx, key, window) }
	var ipSoft, subnetSoft, deviceVelocity bool
	if in.IP != "" {
		n10, err := peek(s.bucket("otp:send:ip10m:", in.IP), 10*time.Minute)
		if err != nil {
			return r, err
		}
		nDay, err := peek(s.bucket("otp:send:ipd:", in.IP), 24*time.Hour)
		if err != nil {
			return r, err
		}
		ipSoft = n10 >= otpIPSoftPer10m || nDay >= otpIPSoftPerDay
		if sn := subnetOf(in.IP); sn != "" {
			nNet, err := peek(s.bucket("otp:send:net:", sn), 24*time.Hour)
			if err != nil {
				return r, err
			}
			subnetSoft = nNet >= otpSubnetSoftPerDay
		}
	}
	if !known {
		deviceVelocity = priorSends >= 2
		if in.DeviceInstallID != "" && !deviceVelocity {
			nDev, err := peek(s.bucket("otp:send:dev:", in.DeviceInstallID), time.Hour)
			if err != nil {
				return r, err
			}
			deviceVelocity = nDev >= otpDeviceSoftPerHour
		}
	}
	switch {
	case r.strict:
		r.signal = signalStrict
	case ipSoft:
		r.signal = signalIPSoft
	case subnetSoft:
		r.signal = signalSubnetSoft
	case deviceVelocity:
		r.signal = signalDeviceVelocity
	}
	return r, nil
}

// captchaRequired is the 400 the client answers by showing the challenge widget and retrying the
// request with its token. The extension fields tell the client which widget to render.
func (s *service) captchaRequired(detail string) *apperr.Error {
	e := apperr.BadRequest(apperr.CodeCaptchaFailed, detail).
		With("captchaRequired", true).
		With("captchaAction", botchallenge.ActionOTPRequest)
	if s.challenge != nil {
		e = e.With("captchaProvider", s.challenge.Provider()).With("captchaSiteKey", s.challenge.SiteKey())
	}
	return e
}

// checkBotChallenge verifies the request's challenge token once a risk signal fired. It returns
// failOpen=true when the provider is down and the device is known for this phone (doc 12 §2.2:
// fail closed for new devices, fail open with 1 send per 10 min for known ones).
func (s *service) checkBotChallenge(ctx context.Context, in StartOTPInput, risk otpRisk) (failOpen bool, err error) {
	token := strings.TrimSpace(in.CaptchaToken)
	if token == "" {
		s.metrics.challenge.WithLabelValues(risk.signal, "missing").Inc()
		return false, s.captchaRequired("Complete the check to get a code.")
	}
	// Single use: a token is spent once here even if the provider would accept it again.
	sum := sha256.Sum256([]byte(token))
	d, err := s.deps.RateLimit.Allow(ctx, "otp:captcha:"+hex.EncodeToString(sum[:16]), 1, captchaReplayWindow)
	if err != nil {
		return false, err
	}
	if !d.Allowed {
		s.metrics.challenge.WithLabelValues(risk.signal, "replayed").Inc()
		return false, s.captchaRequired("That check has already been used. Please try again.")
	}
	verr := botchallenge.ErrUnavailable
	if s.challenge != nil {
		verr = s.challenge.Verify(ctx, botchallenge.Check{Token: token, RemoteIP: in.IP, Hostname: in.Host,
			Action: botchallenge.ActionOTPRequest})
	}
	switch {
	case verr == nil:
		s.metrics.challenge.WithLabelValues(risk.signal, "passed").Inc()
		return false, nil
	case errors.Is(verr, botchallenge.ErrFailed):
		s.metrics.challenge.WithLabelValues(risk.signal, "failed").Inc()
		return false, s.captchaRequired("The check did not pass. Please try again.")
	}
	// Provider down, or an unexpected error: no verdict.
	if risk.knownForPhone {
		s.metrics.challenge.WithLabelValues(risk.signal, "unavailable_open").Inc()
		s.deps.Logger.WarnContext(ctx, "bot challenge unavailable; failing open for a known device",
			"log.stream", "security", "signal", risk.signal, "error", verr.Error())
		return true, nil
	}
	s.metrics.challenge.WithLabelValues(risk.signal, "unavailable_closed").Inc()
	s.deps.Logger.WarnContext(ctx, "bot challenge unavailable; failing closed",
		"log.stream", "security", "signal", risk.signal, "error", verr.Error())
	return false, apperr.Unavailable("", "We could not check this request right now. Please try again in a minute.")
}

// phoneLockedUntil returns when an OTP lock on the phone ends, or the zero time when there is none.
func (s *service) phoneLockedUntil(ctx context.Context, q db.Querier, phone string, now time.Time) (time.Time, error) {
	var until time.Time
	err := q.QueryRow(ctx, `SELECT locked_until FROM otp_phone_locks WHERE phone_hmac = $1 AND locked_until > $2`,
		auth.MAC(s.limKey, []byte(phone)), now).Scan(&until)
	if db.IsNoRows(err) {
		return time.Time{}, nil
	}
	return until, err
}

func lockedError(until, now time.Time) *apperr.Error {
	return apperr.TooManyRequests(apperr.CodeRateLimited, int(until.Sub(now).Seconds())+1)
}

// lockPhone locks OTP login for the phone for otpLockFor and reports whether a lock notice SMS is
// due (at most one per otpLockNoticeEvery). The notice timestamp is claimed here, in q's
// transaction, so concurrent failures send it once.
func (s *service) lockPhone(ctx context.Context, q db.Querier, phone string, now time.Time) (bool, error) {
	var notify bool
	err := q.QueryRow(ctx, `INSERT INTO otp_phone_locks AS l (phone_hmac, locked_until, notice_sent_at, created_at, updated_at)
		VALUES ($1, $2, $3, $3, $3)
		ON CONFLICT (phone_hmac) DO UPDATE SET
		  locked_until = GREATEST(l.locked_until, EXCLUDED.locked_until),
		  notice_sent_at = CASE WHEN l.notice_sent_at IS NULL OR l.notice_sent_at <= $4 THEN $3 ELSE l.notice_sent_at END,
		  updated_at = $3
		RETURNING notice_sent_at = $3`,
		auth.MAC(s.limKey, []byte(phone)), now.Add(otpLockFor), now, now.Add(-otpLockNoticeEvery)).Scan(&notify)
	return notify, err
}
