// Package turnstile verifies Cloudflare Turnstile tokens with the siteverify API (doc 12 §2.2):
// managed widget, action "otp_request", remoteip sent, hostname and action checked. Turnstile
// itself rejects a token used twice ("timeout-or-duplicate").
package turnstile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
)

// DefaultEndpoint is Cloudflare's siteverify URL.
const DefaultEndpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// maxTokenLen is Turnstile's documented token limit.
const maxTokenLen = 2048

// Verifier calls siteverify.
type Verifier struct {
	siteKey  string
	secret   string
	endpoint string
	client   *http.Client
}

// Option configures a Verifier.
type Option func(*Verifier)

// WithEndpoint points the verifier at another siteverify URL (tests).
func WithEndpoint(u string) Option { return func(v *Verifier) { v.endpoint = u } }

// WithHTTPClient replaces the HTTP client (tests, proxies).
func WithHTTPClient(c *http.Client) Option { return func(v *Verifier) { v.client = c } }

// New returns a Turnstile verifier. siteKey is public; secret stays server-side.
func New(siteKey, secret string, opts ...Option) *Verifier {
	v := &Verifier{siteKey: siteKey, secret: secret, endpoint: DefaultEndpoint,
		client: &http.Client{Timeout: 5 * time.Second}}
	for _, o := range opts {
		o(v)
	}
	return v
}

type siteverifyResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
}

// Verify implements botchallenge.Verifier.
func (v *Verifier) Verify(ctx context.Context, c botchallenge.Check) error {
	token := strings.TrimSpace(c.Token)
	if token == "" || len(token) > maxTokenLen {
		return botchallenge.ErrFailed
	}
	form := url.Values{"secret": {v.secret}, "response": {token}}
	if c.RemoteIP != "" {
		form.Set("remoteip", c.RemoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: %v", botchallenge.ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", botchallenge.ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("%w: siteverify status %d", botchallenge.ErrUnavailable, res.StatusCode)
	}
	var out siteverifyResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return fmt.Errorf("%w: decode: %v", botchallenge.ErrUnavailable, err)
	}
	if !out.Success {
		if slices.Contains(out.ErrorCodes, "internal-error") {
			return fmt.Errorf("%w: %s", botchallenge.ErrUnavailable, strings.Join(out.ErrorCodes, ","))
		}
		if slices.Contains(out.ErrorCodes, "invalid-input-secret") || slices.Contains(out.ErrorCodes, "missing-input-secret") {
			// Our configuration is wrong: treat as an outage so it pages instead of blaming users.
			return fmt.Errorf("%w: %s", botchallenge.ErrUnavailable, strings.Join(out.ErrorCodes, ","))
		}
		return fmt.Errorf("%w: %s", botchallenge.ErrFailed, strings.Join(out.ErrorCodes, ","))
	}
	if c.Hostname != "" && !strings.EqualFold(out.Hostname, c.Hostname) {
		return fmt.Errorf("%w: hostname %q", botchallenge.ErrFailed, out.Hostname)
	}
	if c.Action != "" && out.Action != c.Action {
		return fmt.Errorf("%w: action %q", botchallenge.ErrFailed, out.Action)
	}
	return nil
}

// SiteKey implements botchallenge.Verifier.
func (v *Verifier) SiteKey() string { return v.siteKey }

// Provider implements botchallenge.Verifier.
func (v *Verifier) Provider() string { return "turnstile" }

var _ botchallenge.Verifier = (*Verifier)(nil)
