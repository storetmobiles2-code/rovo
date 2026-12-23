package config

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestBusinessDetailsAreOptionalAndReported(t *testing.T) {
	c, err := Load(env(map[string]string{"ROVO_DATABASE_URL": "postgres://x@db/rovo"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Business != (Business{}) {
		t.Fatalf("business details must never have defaults, got %+v", c.Business)
	}
	missing := c.Business.Missing()
	for _, want := range []string{"ROVO_LEGAL_NAME", "ROVO_LEGAL_ADDRESS", "ROVO_LEGAL_FSSAI", "ROVO_SUPPORT_PHONE", "ROVO_GRIEVANCE_NAME"} {
		if !slices.Contains(missing, want) {
			t.Errorf("Missing() lacks %s: %v", want, missing)
		}
	}
	if slices.Contains(missing, "ROVO_LEGAL_CIN") {
		t.Error("a CIN exists only for companies, so it must not be reported as missing")
	}
	if !strings.Contains(c.Summary()["business_missing"], "ROVO_LEGAL_NAME") {
		t.Error("the start-up summary must list missing company details")
	}
}

func TestBusinessDetailsValidation(t *testing.T) {
	// Structurally valid test values, not real registrations.
	good := map[string]string{
		"ROVO_DATABASE_URL": "postgres://x@db/rovo",
		"ROVO_LEGAL_NAME":   "Test Company", "ROVO_LEGAL_ADDRESS": "Test address",
		"ROVO_LEGAL_CIN": "U00000TS2026PTC000000", "ROVO_LEGAL_GSTIN": "36AAAAA0000A1Z5", "ROVO_LEGAL_FSSAI": "00000000000000",
		"ROVO_SUPPORT_PHONE": "+910000000000", "ROVO_SUPPORT_WHATSAPP": "+910000000000", "ROVO_SUPPORT_EMAIL": "help@example.com",
		"ROVO_GRIEVANCE_NAME": "Test Officer", "ROVO_GRIEVANCE_DESIGNATION": "Grievance Officer",
		"ROVO_GRIEVANCE_PHONE": "+910000000000", "ROVO_GRIEVANCE_EMAIL": "grievance@example.com",
	}
	c, err := Load(env(good))
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Business.Missing(); len(m) != 0 {
		t.Errorf("missing = %v, want none", m)
	}
	for k, bad := range map[string]string{
		"ROVO_LEGAL_CIN": "U123", "ROVO_LEGAL_GSTIN": "36AAAAA", "ROVO_LEGAL_FSSAI": "1362399900012",
		"ROVO_SUPPORT_PHONE": "98765 43210", "ROVO_SUPPORT_WHATSAPP": "9876543210",
		"ROVO_SUPPORT_EMAIL": "help at example", "ROVO_GRIEVANCE_PHONE": "+91-40-123", "ROVO_GRIEVANCE_EMAIL": "Officer <g@example.com>",
	} {
		m := maps.Clone(good)
		m[k] = bad
		if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%q: want an error naming the variable, got %v", k, bad, err)
		}
	}
}
