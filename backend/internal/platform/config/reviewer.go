package config

import (
	"fmt"
	"regexp"
	"strings"
)

// Store reviewer sign-in (ROVO_REVIEWER_LOGINS): "phone:code" pairs separated by commas. A fixed
// code is weaker than one that changes every time, so weak codes stop the service from starting.

// maxReviewerLogins is enough for one number per store and a spare.
const maxReviewerLogins = 4

var (
	reviewerPhoneRe = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
	reviewerCodeRe  = regexp.MustCompile(`^[0-9]{6}$`)
)

// parseReviewerLogins reads the pairs. Errors name the entry by position and never show a code.
func parseReviewerLogins(v string) (map[string]string, []error) {
	if v == "" {
		return nil, nil
	}
	var errs []error
	bad := func(i int, format string, args ...any) {
		errs = append(errs, fmt.Errorf("ROVO_REVIEWER_LOGINS entry %d: %s", i+1, fmt.Sprintf(format, args...)))
	}
	out := map[string]string{}
	codes := map[string]bool{}
	entries := strings.Split(v, ",")
	if len(entries) > maxReviewerLogins {
		errs = append(errs, fmt.Errorf("ROVO_REVIEWER_LOGINS: at most %d numbers", maxReviewerLogins))
	}
	for i, e := range entries {
		phone, code, ok := strings.Cut(strings.TrimSpace(e), ":")
		phone, code = strings.TrimSpace(phone), strings.TrimSpace(code)
		switch {
		case !ok:
			bad(i, "want phone:code")
			continue
		case !reviewerPhoneRe.MatchString(phone):
			bad(i, "the phone must be +91 and a 10-digit mobile number")
			continue
		case !reviewerCodeRe.MatchString(code):
			bad(i, "the code must be 6 digits")
			continue
		}
		if why := weakCode(code, phone); why != "" {
			bad(i, "the code is too easy to guess: %s", why)
			continue
		}
		if _, dup := out[phone]; dup {
			bad(i, "the phone is listed twice")
			continue
		}
		if codes[code] {
			bad(i, "each phone needs its own code")
			continue
		}
		out[phone], codes[code] = code, true
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// weakCode says why a six-digit code is guessable, or "".
func weakCode(code, phone string) string {
	distinct := map[rune]bool{}
	for _, d := range code {
		distinct[d] = true
	}
	if len(distinct) < 4 {
		return "use at least 4 different digits"
	}
	run := 1
	for i := 1; i < len(code); i++ {
		step := int(code[i]) - int(code[i-1])
		if i > 1 && step == int(code[i-1])-int(code[i-2]) && step >= -1 && step <= 1 {
			run++
		} else {
			run = 1
		}
		if run >= 3 { // four digits in a row, such as 1234, 9876 or 5555
			return "it has four digits in order"
		}
	}
	if strings.Contains(phone, code) || strings.HasSuffix(phone, code[2:]) {
		return "it is part of the phone number"
	}
	return ""
}
