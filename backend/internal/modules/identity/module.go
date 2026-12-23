// Package identity owns phone-OTP auth, admin email+argon2id+TOTP login, access/refresh token
// issuance with reuse detection, sessions and RBAC subject resolution (charter §3, doc 12).
//
// Implemented: member phone-OTP login with the OTP abuse defences (risk-based bot challenge, SMS
// budget breaker, failed-verify lockout), admin password + TOTP login with setup links, step-up and
// recovery codes, refresh rotation with reuse detection, logout and the server-side session check.
package identity

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// Service is the identity module's public API (charter §5). It also satisfies the httpx
// Authenticator/SessionChecker ports used by the middleware chain.
type Service interface {
	// StartOTP issues a login OTP challenge for an India mobile and sends the code.
	StartOTP(ctx context.Context, in StartOTPInput) (Challenge, error)
	// VerifyOTP checks an OTP and establishes a session, returning the issued tokens.
	VerifyOTP(ctx context.Context, in VerifyOTPInput) (Tokens, error)
	// Refresh rotates a refresh token and mints a new access token (12 §4.3).
	Refresh(ctx context.Context, refreshToken string, aud auth.Audience, ip string) (Tokens, error)
	// Logout revokes a session; unknown or already-revoked sessions are a no-op.
	Logout(ctx context.Context, sessionID uuid.UUID) error
	// LogoutByRefreshToken revokes the session a refresh token belongs to and reports whether one
	// was found (used when the access token has already expired).
	LogoutByRefreshToken(ctx context.Context, refreshToken string) (bool, error)
	// Verify authenticates an access token for an audience (httpx.Authenticator).
	Verify(token string, aud auth.Audience) (*auth.Principal, error)
	// SessionValid reports whether a server-side session is still active (httpx.SessionChecker).
	SessionValid(sessionID uuid.UUID) bool
	// EvaluateOTPBreaker recomputes the global SMS budget breaker (run every 5 min by a job).
	EvaluateOTPBreaker(ctx context.Context) (BreakerState, error)

	// AdminLogin checks an admin's email and password and returns an MFA token (12 §3.1).
	AdminLogin(ctx context.Context, in AdminLoginInput) (AdminChallenge, error)
	// AdminMFA completes admin login with a TOTP or a recovery code and opens the session.
	AdminMFA(ctx context.Context, in AdminMFAInput) (AdminSession, error)
	// StartAdminSetup opens a setup link and returns a new authenticator secret to scan.
	StartAdminSetup(ctx context.Context, token string) (TOTPEnrolment, error)
	// CompleteAdminSetup sets the password, confirms the authenticator and returns recovery codes.
	CompleteAdminSetup(ctx context.Context, in AdminSetupInput) ([]string, error)
	// AdminStepUp confirms a fresh TOTP for the session and returns when the step-up lapses.
	AdminStepUp(ctx context.Context, p *auth.Principal, totp string) (time.Time, error)
	// RequireStepUp returns 401 STEP_UP_REQUIRED unless the admin session stepped up recently.
	RequireStepUp(ctx context.Context, p *auth.Principal) error
	// ChangeAdminPassword replaces the password (step-up required) and ends other sessions.
	ChangeAdminPassword(ctx context.Context, p *auth.Principal, current, next string) error
	// StartTOTPEnrolment issues a new authenticator secret (step-up required unless re-enrolling).
	StartTOTPEnrolment(ctx context.Context, p *auth.Principal) (TOTPEnrolment, error)
	// ConfirmTOTPEnrolment activates the new authenticator and returns fresh recovery codes.
	ConfirmTOTPEnrolment(ctx context.Context, p *auth.Principal, totp string) ([]string, error)

	// StartAgreementOTP sends a partner-agreement code to the signed-in member's phone.
	StartAgreementOTP(ctx context.Context, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error)
	// ConfirmAgreementOTP checks and uses up a partner-agreement code.
	ConfirmAgreementOTP(ctx context.Context, userID, challengeID uuid.UUID, code string) error
	// StartDeletionOTP sends the code that confirms deleting the signed-in member's account.
	StartDeletionOTP(ctx context.Context, userID uuid.UUID, aud auth.Audience, ip string) (Challenge, error)
	// CheckDeletionOTP checks and uses up a deletion code inside the caller's transaction, which
	// must commit even when the check fails so that the attempt counts.
	CheckDeletionOTP(ctx context.Context, tx pgx.Tx, phone string, challengeID uuid.UUID, code string) (CodeCheck, error)
	// GrantRestaurantRole gives a member a restaurant owner or staff role inside the caller's
	// transaction and returns the user_roles id.
	GrantRestaurantRole(ctx context.Context, tx pgx.Tx, userID, restaurantID uuid.UUID, role auth.Role, grantedBy uuid.UUID) (uuid.UUID, error)
	// GrantRiderRole gives a member the RIDER role in a city inside the caller's transaction (ops
	// approve a rider) and returns the user_roles id. A live grant is reused.
	GrantRiderRole(ctx context.Context, tx pgx.Tx, userID, cityID, grantedBy uuid.UUID) (uuid.UUID, error)
	// RevokeRiderRole ends a member's live RIDER grants inside the caller's transaction (ops
	// suspend a rider).
	RevokeRiderRole(ctx context.Context, tx pgx.Tx, userID, revokedBy uuid.UUID, reason string) error
}

// OTPSender delivers a one-time code to a phone. The composition root supplies the adapter
// (fake outbox locally and in CI; WhatsApp at launch, doc 34 §1; SMS later).
type OTPSender interface {
	// Channel is how codes go out: "WHATSAPP" or "SMS" (otp_challenges.channel).
	Channel() string
	SendOTP(ctx context.Context, phoneE164, code string, aud auth.Audience) error
	// SendOTPLockNotice tells the phone that OTP login is paused until the given time after
	// repeated wrong codes (doc 12 §2.2). It carries no code and no link.
	SendOTPLockNotice(ctx context.Context, phoneE164 string, aud auth.Audience, until time.Time) error
}

// StartOTPInput is a login OTP request.
type StartOTPInput struct {
	Phone    string
	Audience auth.Audience
	IP       string // caller IP for rate limiting; may be empty
	// Host is the app host the request came to, without a port; the bot challenge checks it.
	Host string
	// CaptchaToken is the bot challenge token, sent only after the server asked for one.
	CaptchaToken string
	// DeviceInstallID is the client's random install id, if sent; it feeds the risk signals.
	DeviceInstallID string
}

// Challenge is an issued OTP challenge.
type Challenge struct {
	ID                 uuid.UUID
	ExpiresAt          time.Time
	ResendAfterSeconds int
	// Channel is how the code went out: WHATSAPP or SMS.
	Channel string
}

// VerifyOTPInput is an OTP verification attempt.
type VerifyOTPInput struct {
	ChallengeID     uuid.UUID
	Code            string
	Audience        auth.Audience
	DeviceInstallID string
	IP              string
	UserAgent       string
}

// Tokens is a freshly minted session's token pair and metadata.
type Tokens struct {
	AccessToken     string
	AccessExpiresAt time.Time
	RefreshToken    string
	// RefreshMaxAge is the refresh cookie lifetime: the time left until the session's absolute expiry.
	RefreshMaxAge time.Duration
	Principal     *auth.Principal
	IsNewUser     bool
}

type service struct {
	deps      *app.Deps
	tokens    *auth.Issuer
	sender    OTPSender
	challenge botchallenge.Verifier
	metrics   *otpMetrics
	otpKey    []byte // HMAC pepper for OTP codes; derived, never stored in the DB
	limKey    []byte // HMAC key for phone-based rate-limit bucket names

	adminKey  []byte // HMAC key for admin email throttle rows
	rcKey     []byte // HMAC key for admin recovery codes
	dummyOnce sync.Once
	dummyHash string // argon2id hash verified for unknown admin emails (equal timing)
}

// New constructs the identity module. sender may be nil, in which case OTP requests fail closed;
// challenge may be nil, in which case requests that need a bot challenge fail closed.
func New(deps *app.Deps, sender OTPSender, challenge botchallenge.Verifier) *app.Module {
	s := &service{deps: deps, tokens: deps.Tokens, sender: sender, challenge: challenge, metrics: newOTPMetrics(deps.Metrics)}
	if deps.Config != nil {
		s.otpKey = deps.Config.DeriveKey("otp-pepper")
		s.limKey = deps.Config.DeriveKey("phone-hmac")
		s.adminKey = deps.Config.DeriveKey("admin-email-hmac")
		s.rcKey = deps.Config.DeriveKey("admin-recovery-code")
	}
	return &app.Module{Name: app.ServiceIdentity, Service: Service(s), Routes: s.registerRoutes, Jobs: s.registerJobs}
}

// Verify delegates to the platform issuer.
func (s *service) Verify(token string, aud auth.Audience) (*auth.Principal, error) {
	if s.tokens == nil {
		return nil, auth.ErrTokenInvalid
	}
	return s.tokens.Verify(token, aud)
}

// SessionValid reports whether the session exists, is not revoked and is inside its absolute
// lifetime (AUTH-D05). It fails closed: a lookup error counts as invalid.
func (s *service) SessionValid(sessionID uuid.UUID) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var ok bool
	err := s.deps.Pool.QueryRow(ctx, `SELECT revoked_at IS NULL AND absolute_expires_at > $2
		FROM sessions WHERE id = $1`, sessionID, s.deps.Clock.Now()).Scan(&ok)
	return err == nil && ok
}

var _ httpx.Authenticator = (*service)(nil)
var _ httpx.SessionChecker = (*service)(nil)
