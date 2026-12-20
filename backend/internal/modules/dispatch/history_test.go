package dispatch

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHistoryCursorRoundTrip(t *testing.T) {
	c := historyCursor{at: time.Date(2026, 12, 20, 4, 5, 6, 789000, time.UTC), id: uuid.New()}
	got, err := decodeHistoryCursor(*encodeHistoryCursor(c))
	if err != nil || !got.at.Equal(c.at) || got.id != c.id {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	for _, bad := range []string{"%%", "bm8", "MTIz", "YWJjX2RlZg"} {
		if _, err := decodeHistoryCursor(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if c, err := decodeHistoryCursor(""); c != nil || err != nil {
		t.Errorf("empty = %v %v", c, err)
	}
}
