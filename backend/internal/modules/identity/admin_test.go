package identity

import (
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
)

func TestCheckAdminPassword(t *testing.T) {
	cases := []struct {
		pw, want string
	}{
		{"short-pass1", "PASSWORD_TOO_SHORT"},
		{strings.Repeat("ab1", 43), "PASSWORD_TOO_LONG"},
		{"password1234", "PASSWORD_COMMON"},
		{"PassWord1234", "PASSWORD_COMMON"},
		{"zzzzzzzzzzzzzz", "PASSWORD_COMMON"},
		{"abcdabcdabcdabcd", "PASSWORD_COMMON"},
		{"my-asha.kumar-secret", "PASSWORD_CONTAINS_EMAIL"},
		{"violet-harbour-lantern-42", ""},
		{"ｖｉｏｌｅｔ-harbour-42", ""}, // full-width letters normalise under NFKC
	}
	for _, c := range cases {
		_, err := checkAdminPassword(c.pw, "Asha.Kumar@rovo.test")
		got := ""
		if e, ok := apperr.As(err); ok && len(e.Fields) == 1 {
			got = e.Fields[0].Code
		} else if err != nil {
			t.Fatalf("%q: unexpected error %v", c.pw, err)
		}
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.pw, got, c.want)
		}
	}
	if pw, _ := checkAdminPassword("ｖｉｏｌｅｔ-harbour-42", "x@y.z"); pw != "violet-harbour-42" {
		t.Errorf("normalised = %q", pw)
	}
}

func TestThrottleWait(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	start := now.Add(-10 * time.Minute)
	if d := throttleWait(now, 2, start, now, nil); d != 0 {
		t.Errorf("2 failures wait %v, want 0", d)
	}
	if d := throttleWait(now, 3, start, now, nil); d != time.Second {
		t.Errorf("3 failures wait %v, want 1s", d)
	}
	if d := throttleWait(now, 5, start, now.Add(-time.Second), nil); d != 3*time.Second {
		t.Errorf("5 failures wait %v, want 3s", d)
	}
	if d := throttleWait(now, 9, start, now, nil); d != adminMaxDelay {
		t.Errorf("9 failures wait %v, want cap %v", d, adminMaxDelay)
	}
	if d := throttleWait(now, 9, now.Add(-2*time.Hour), now, nil); d != 0 {
		t.Errorf("expired window wait %v, want 0", d)
	}
	until := now.Add(7 * time.Minute)
	if d := throttleWait(now, 0, start, now, &until); d != 7*time.Minute {
		t.Errorf("locked wait %v, want 7m", d)
	}
}

func TestRecoveryCodes(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c := newRecoveryCode()
		if len(c) != 11 || c[5] != '-' || strings.ContainsAny(c, "ILOU") {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) != 200 {
		t.Errorf("duplicate recovery codes")
	}
	if normaliseRecoveryCode("ab1cd ef-2gh") != "AB1CDEF2GH" {
		t.Errorf("normalise = %q", normaliseRecoveryCode("ab1cd ef-2gh"))
	}
}
