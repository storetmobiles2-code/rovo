package botchallengefake

import (
	"context"
	"errors"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
)

func TestVerify(t *testing.T) {
	cases := map[string]error{
		"anything":      nil,
		"":              botchallenge.ErrFailed,
		"  ":            botchallenge.ErrFailed,
		"fail":          botchallenge.ErrFailed,
		"fail-please":   botchallenge.ErrFailed,
		"unavailable-1": botchallenge.ErrUnavailable,
	}
	for tok, want := range cases {
		if err := (Verifier{}).Verify(context.Background(), botchallenge.Check{Token: tok}); !errors.Is(err, want) {
			t.Errorf("Verify(%q) = %v, want %v", tok, err, want)
		}
	}
}
