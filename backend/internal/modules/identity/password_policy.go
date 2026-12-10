package identity

import (
	"bufio"
	_ "embed"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
)

// Admin password policy (doc 12 §3.1, NIST SP 800-63B-4): 12–128 characters after NFKC
// normalisation, no composition rules, no expiry, not a known breached or common password, and
// not containing the email local part.
const (
	adminPasswordMin = 12
	adminPasswordMax = 128
)

//go:embed data/common_passwords.txt
var commonPasswordsRaw string

var commonPasswords = func() map[string]struct{} {
	m := map[string]struct{}{}
	sc := bufio.NewScanner(strings.NewReader(commonPasswordsRaw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m[strings.ToLower(norm.NFKC.String(line))] = struct{}{}
	}
	return m
}()

// normalisePassword applies NFKC so visually identical passwords hash the same.
func normalisePassword(pw string) string { return norm.NFKC.String(pw) }

// checkAdminPassword validates a new admin password for email and returns it normalised.
func checkAdminPassword(pw, email string) (string, error) {
	pw = normalisePassword(pw)
	fail := func(code, detail string) (string, error) {
		return "", apperr.Validation(apperr.FieldError{Field: "password", Code: code, Detail: detail})
	}
	n := utf8.RuneCountInString(pw)
	switch {
	case n < adminPasswordMin:
		return fail("PASSWORD_TOO_SHORT", "Use at least 12 characters.")
	case n > adminPasswordMax:
		return fail("PASSWORD_TOO_LONG", "Use at most 128 characters.")
	}
	lower := strings.ToLower(pw)
	if _, bad := commonPasswords[lower]; bad || repetitive(lower) {
		return fail("PASSWORD_COMMON", "This password is too common. Choose another.")
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 3 && strings.Contains(lower, local) {
		return fail("PASSWORD_CONTAINS_EMAIL", "Do not use your email address in the password.")
	}
	return pw, nil
}

// repetitive reports a password made of one repeated character or a short repeated chunk
// (e.g. "abcabcabcabc"), which no list can enumerate fully.
func repetitive(pw string) bool {
	r := []rune(pw)
	for size := 1; size <= 4 && size < len(r); size++ {
		if len(r)%size != 0 {
			continue
		}
		same := true
		for i := size; i < len(r); i++ {
			if r[i] != r[i%size] {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
