package config

import (
	"strings"
	"testing"
)

func TestReviewerLogins(t *testing.T) {
	const phone = "+919812345670"
	for _, tc := range []struct {
		name, in, wantErr string
	}{
		{"one number", phone + ":804213", ""},
		{"spaces are fine", " " + phone + " : 804213 , +919812345671:580246 ", ""},
		{"no code", phone, "want phone:code"},
		{"empty code", phone + ":", "6 digits"},
		{"short code", phone + ":80421", "6 digits"},
		{"long code", phone + ":8042131", "6 digits"},
		{"letters", phone + ":80a213", "6 digits"},
		{"not an Indian mobile", "+14155550100:804213", "10-digit mobile"},
		{"wildcard phone", "*:804213", "10-digit mobile"},
		{"all zeros", phone + ":000000", "different digits"},
		{"two digits", phone + ":121212", "different digits"},
		{"three digits", phone + ":112233", "different digits"},
		{"repeated half", phone + ":804804", "different digits"},
		{"counting up", phone + ":123456", "in order"},
		{"counting down", phone + ":987654", "in order"},
		{"counting inside", phone + ":823457", "in order"},
		{"same digit four times", phone + ":422229", "different digits"},
		{"mirrored", phone + ":479974", "different digits"},
		{"start of the phone", "+919804213670:804213", "phone number"},
		{"end of the phone", "+919812804213:804213", "phone number"},
		{"last four of the phone", "+919812804213:964213", "phone number"},
		{"phone twice", phone + ":804213," + phone + ":580246", "listed twice"},
		{"code twice", phone + ":804213,+919812345671:804213", "its own code"},
		{"trailing comma", phone + ":804213,", "want phone:code"},
		{"too many", "+919812345670:804213,+919812345671:580246,+919812345672:690275,+919812345673:730816,+919812345674:916407", "at most 4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, errs := parseReviewerLogins(tc.in)
			if tc.wantErr == "" {
				if len(errs) > 0 || got[phone] != "804213" {
					t.Fatalf("got %v, errors %v", got, errs)
				}
				return
			}
			if got != nil {
				t.Error("a refused setting must not turn anything on")
			}
			var all []string
			for _, e := range errs {
				all = append(all, e.Error())
			}
			msg := strings.Join(all, "; ")
			if !strings.Contains(msg, tc.wantErr) {
				t.Errorf("errors = %q, want %q", msg, tc.wantErr)
			}
			if _, code, _ := strings.Cut(tc.in, ":"); len(code) >= 6 && strings.Contains(msg, code[:6]) {
				t.Errorf("the error shows a code: %q", msg)
			}
		})
	}
	if got, errs := parseReviewerLogins(""); got != nil || errs != nil {
		t.Errorf("unset must be off: %v %v", got, errs)
	}
}

func TestReviewerLoginsStopStartAndStayOutOfTheSummary(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			return map[string]string{"ROVO_ENV": "test", "ROVO_DATABASE_URL": "postgres://x/y", "ROVO_REVIEWER_LOGINS": v}[k]
		}
	}
	if _, err := Load(env("+919812345670:123456")); err == nil || !strings.Contains(err.Error(), "ROVO_REVIEWER_LOGINS") {
		t.Fatalf("a weak code must stop the service: %v", err)
	}
	c, err := Load(env("+919812345670:804213"))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c.Summary() {
		if strings.Contains(v, "804213") || strings.Contains(v, "9812345670") {
			t.Errorf("summary %s shows the reviewer login: %q", k, v)
		}
	}
	if c.Summary()["reviewer_logins"] != "1" {
		t.Errorf("summary = %q", c.Summary()["reviewer_logins"])
	}
}
