// Package botchallengefake accepts any non-empty token so local dev, CI and E2E run offline with no
// third-party script (RV-020). A token starting with "fail" is rejected and one starting with
// "unavailable" reports the provider as down, so tests can drive the negative paths.
package botchallengefake

import (
	"context"
	"strings"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
)

// SiteKey is the site key the fake adapter reports; the web widget renders a plain button for it.
const SiteKey = "fake"

// Verifier is the fake adapter.
type Verifier struct{}

// Verify implements botchallenge.Verifier.
func (Verifier) Verify(_ context.Context, c botchallenge.Check) error {
	t := strings.TrimSpace(c.Token)
	switch {
	case t == "", strings.HasPrefix(t, "fail"):
		return botchallenge.ErrFailed
	case strings.HasPrefix(t, "unavailable"):
		return botchallenge.ErrUnavailable
	}
	return nil
}

// SiteKey implements botchallenge.Verifier.
func (Verifier) SiteKey() string { return SiteKey }

// Provider implements botchallenge.Verifier.
func (Verifier) Provider() string { return "fake" }

var _ botchallenge.Verifier = Verifier{}
