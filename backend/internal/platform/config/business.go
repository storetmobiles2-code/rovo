package config

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
)

// Business is the public identity of the company behind the platform: what the legal, contact and
// help pages must show (docs 09 LEG-CP-001/002, LEG-FSS). Every field is optional so the service
// starts without it, but nothing is ever made up: an empty value is reported by Missing and the
// pages say that it is not published yet.
type Business struct {
	LegalName string
	Address   string
	CIN       string
	GSTIN     string
	FSSAI     string

	SupportPhone    string // E.164
	SupportWhatsApp string // E.164
	SupportEmail    string
	SupportHours    string

	GrievanceName        string
	GrievanceDesignation string
	GrievancePhone       string // E.164
	GrievanceEmail       string
}

type businessField struct {
	env   string
	value *string
	// required fields must be set before real customers use the service.
	required bool
	valid    *regexp.Regexp
	want     string
}

var (
	contactPhoneRe = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	cinRe          = regexp.MustCompile(`^[LUF][0-9]{5}[A-Z]{2}[0-9]{4}[A-Z]{3}[0-9]{6}$`)
	gstinRe        = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)
	fssaiRe        = regexp.MustCompile(`^[0-9]{14}$`)
)

func (b *Business) fields() []businessField {
	const phone = "an international number such as +91 and ten digits"
	return []businessField{
		{env: "ROVO_LEGAL_NAME", value: &b.LegalName, required: true},
		{env: "ROVO_LEGAL_ADDRESS", value: &b.Address, required: true},
		{env: "ROVO_LEGAL_CIN", value: &b.CIN, valid: cinRe, want: "a 21-character CIN"},
		{env: "ROVO_LEGAL_GSTIN", value: &b.GSTIN, required: true, valid: gstinRe, want: "a 15-character GSTIN"},
		{env: "ROVO_LEGAL_FSSAI", value: &b.FSSAI, required: true, valid: fssaiRe, want: "a 14-digit FSSAI licence number"},
		{env: "ROVO_SUPPORT_PHONE", value: &b.SupportPhone, required: true, valid: contactPhoneRe, want: phone},
		{env: "ROVO_SUPPORT_WHATSAPP", value: &b.SupportWhatsApp, valid: contactPhoneRe, want: phone},
		{env: "ROVO_SUPPORT_EMAIL", value: &b.SupportEmail, required: true},
		{env: "ROVO_SUPPORT_HOURS", value: &b.SupportHours},
		{env: "ROVO_GRIEVANCE_NAME", value: &b.GrievanceName, required: true},
		{env: "ROVO_GRIEVANCE_DESIGNATION", value: &b.GrievanceDesignation, required: true},
		{env: "ROVO_GRIEVANCE_PHONE", value: &b.GrievancePhone, required: true, valid: contactPhoneRe, want: phone},
		{env: "ROVO_GRIEVANCE_EMAIL", value: &b.GrievanceEmail, required: true},
	}
}

// loadBusiness reads the public company details. A value that is set but malformed is an error: a
// wrong licence or phone number on a legal page is worse than a missing one.
func loadBusiness(get func(k, def string) string) (Business, []error) {
	var b Business
	var errs []error
	for _, f := range b.fields() {
		*f.value = get(f.env, "")
		if *f.value == "" {
			continue
		}
		if f.valid != nil && !f.valid.MatchString(*f.value) {
			errs = append(errs, fmt.Errorf("%s must be %s", f.env, f.want))
		}
		if strings.HasSuffix(f.env, "_EMAIL") {
			if a, err := mail.ParseAddress(*f.value); err != nil || a.Address != *f.value {
				errs = append(errs, fmt.Errorf("%s must be an email address", f.env))
			}
		}
	}
	return b, errs
}

// Missing lists the variables for details that must be published before launch and are not set.
func (b Business) Missing() []string {
	var out []string
	for _, f := range b.fields() {
		if f.required && *f.value == "" {
			out = append(out, f.env)
		}
	}
	return out
}
