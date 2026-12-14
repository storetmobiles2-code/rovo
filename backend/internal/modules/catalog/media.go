package catalog

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
)

// Outlet media and translations (doc 11 §2.4, R17). Menu photos, logos and covers are uploaded
// through /uploads and referenced here by file id; the client resizes them before upload (08
// §6.5). Responses carry the image object with a URL built at request time (DB-D13).

// optionalID is a nullable id in a request body. Set tells a JSON null (clear it) from a field
// that was left out (keep it).
type optionalID struct {
	Set bool
	ID  *uuid.UUID
}

// UnmarshalJSON records that the field was present; encoding/json calls it for null too.
func (o *optionalID) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.ID = nil
		return nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(b, &id); err != nil {
		return err
	}
	o.ID = &id
	return nil
}

// checkImage confirms the caller may show fileID as an image of the given purpose: it must be
// their own upload, completed (READY) and made for that purpose. Anything else reads the same
// way to the caller, so another member's file ids do not leak.
func checkImage(ctx context.Context, q db.Querier, fs *files.Service, userID, fileID uuid.UUID, purpose files.Purpose, field string) error {
	f, err := fs.Owned(ctx, q, userID, fileID)
	if apperr.IsCode(err, apperr.CodeNotFound) {
		return fieldErr(field, "NOT_FOUND", "no such upload")
	}
	if err != nil {
		return err
	}
	if f.Purpose != purpose {
		return fieldErr(field, "WRONG_PURPOSE", "upload this image as "+string(purpose))
	}
	if f.Status != files.StatusReady {
		return fieldErr(field, "NOT_READY", "complete the upload first")
	}
	return nil
}

// cleanI18n validates translations of a text field: language codes as keys, blank values
// dropped, the same length cap as the canonical text, and no restricted terms.
func cleanI18n(field string, m map[string]string, maxLen int) ([]byte, error) {
	out := map[string]string{}
	for k, v := range m {
		if !localeRe.MatchString(k) {
			return nil, fieldErr(field, "INVALID_LOCALE", k+" is not a language code")
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if utf8.RuneCountInString(v) > maxLen {
			return nil, fieldErr(field+"."+k, "TOO_LONG", "use at most "+itoa(maxLen)+" characters")
		}
		if restrictedTerm(v) != "" {
			return nil, fieldErr(field+"."+k, "RESTRICTED_TERM", "alcohol and tobacco cannot be listed")
		}
		out[k] = v
	}
	return json.Marshal(out)
}
