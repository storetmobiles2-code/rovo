package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
)

func TestOptionalID(t *testing.T) {
	id := uuid.MustParse("0192a6f4-0000-7000-8000-000000000001")
	cases := []struct {
		body    string
		set     bool
		want    *uuid.UUID
		wantErr bool
	}{
		{`{}`, false, nil, false},
		{`{"imageFileId": null}`, true, nil, false},
		{`{"imageFileId": "` + id.String() + `"}`, true, &id, false},
		{`{"imageFileId": "not-a-uuid"}`, false, nil, true},
		{`{"imageFileId": 7}`, false, nil, true},
	}
	for _, c := range cases {
		var in ItemInput
		err := json.Unmarshal([]byte(c.body), &in)
		if (err != nil) != c.wantErr {
			t.Fatalf("%s: err = %v", c.body, err)
		}
		if c.wantErr {
			continue
		}
		if in.ImageFileID.Set != c.set || (in.ImageFileID.ID == nil) != (c.want == nil) ||
			(c.want != nil && *in.ImageFileID.ID != *c.want) {
			t.Fatalf("%s: got %+v", c.body, in.ImageFileID)
		}
	}
}

func TestCleanI18n(t *testing.T) {
	b, err := cleanI18n("nameI18n", map[string]string{"te": "  చికెన్ టిక్కా ", "hi": "  "}, 80)
	if err != nil || string(b) != `{"te":"చికెన్ టిక్కా"}` {
		t.Fatalf("cleanI18n = %s, %v", b, err)
	}
	for _, c := range []struct {
		in   map[string]string
		code string
	}{
		{map[string]string{"telugu": "x"}, "INVALID_LOCALE"},
		{map[string]string{"te": strings.Repeat("అ", 81)}, "TOO_LONG"},
		{map[string]string{"te": "చల్లని beer"}, "RESTRICTED_TERM"},
	} {
		_, err := cleanI18n("nameI18n", c.in, 80)
		e, ok := apperr.As(err)
		if !ok || len(e.Fields) != 1 || e.Fields[0].Code != c.code {
			t.Fatalf("%v: err = %v, want %s", c.in, err, c.code)
		}
	}
}
