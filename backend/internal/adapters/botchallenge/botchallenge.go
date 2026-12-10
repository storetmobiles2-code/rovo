// Package botchallenge is the port for the bot challenge on OTP requests (doc 12 AUTH-D07, RV-034).
// Adapters live beside it: fake (local, CI, E2E; RV-020) and turnstile (Cloudflare Turnstile).
// Modules depend only on this package, so another provider can replace Turnstile later.
package botchallenge

import (
	"context"
	"errors"
)

// ActionOTPRequest is the action name the client widget sends and the server checks.
const ActionOTPRequest = "otp_request"

// ErrFailed means the token is missing, invalid, expired, already used, or was issued for another
// hostname or action. The caller should ask for a new challenge.
var ErrFailed = errors.New("botchallenge: verification failed")

// ErrUnavailable means the provider could not give a verdict (network error, timeout, 5xx or an
// internal error). The caller decides whether to fail open or closed.
var ErrUnavailable = errors.New("botchallenge: provider unavailable")

// Check is one token to verify.
type Check struct {
	Token    string
	RemoteIP string // the caller's IP; may be empty
	Hostname string // the host the widget ran on, without a port (e.g. app.rovo.in)
	Action   string // expected action, normally ActionOTPRequest
}

// Verifier verifies challenge tokens server-side.
type Verifier interface {
	// Verify returns nil when the token is valid for the hostname and action, ErrFailed when it is
	// not, and ErrUnavailable when no verdict could be obtained.
	Verify(ctx context.Context, c Check) error
	// SiteKey is the public key the client widget renders with ("fake" for the fake adapter).
	SiteKey() string
	// Provider names the adapter ("fake" or "turnstile") for logs and the client.
	Provider() string
}
