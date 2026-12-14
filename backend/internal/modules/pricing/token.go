package pricing

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
)

// A quote id is "q1.<uuid as 32 hex>.<mac>", where mac is HMAC-SHA256 over the quote id, the
// owner and the expiry (unix milliseconds) with ROVO_QUOTE_SIGNING_KEY, truncated to 128 bits and
// base64url-encoded (doc 10 §5.1). A forged id, or one presented by another user, fails the MAC
// check; the expiry comes from the stored row, so a tampered expiry fails it too.

const quoteTokenPrefix = "q1."

func quoteMAC(key []byte, id, userID uuid.UUID, expiresAt time.Time) []byte {
	var exp [8]byte
	binary.BigEndian.PutUint64(exp[:], uint64(expiresAt.UnixMilli()))
	return auth.MAC(key, []byte("rovo/quote/v1"), id[:], userID[:], exp[:])[:16]
}

// signQuoteID returns the signed quote id.
func signQuoteID(key []byte, id, userID uuid.UUID, expiresAt time.Time) string {
	return quoteTokenPrefix + hex.EncodeToString(id[:]) + "." +
		base64.RawURLEncoding.EncodeToString(quoteMAC(key, id, userID, expiresAt))
}

// parseQuoteID splits a signed id into the quote id and its MAC without checking the MAC.
func parseQuoteID(token string) (uuid.UUID, []byte, bool) {
	rest, ok := strings.CutPrefix(token, quoteTokenPrefix)
	if !ok {
		return uuid.Nil, nil, false
	}
	idHex, macB64, ok := strings.Cut(rest, ".")
	if !ok || len(idHex) != 32 {
		return uuid.Nil, nil, false
	}
	raw, err := hex.DecodeString(idHex)
	if err != nil {
		return uuid.Nil, nil, false
	}
	id, err := uuid.FromBytes(raw)
	if err != nil {
		return uuid.Nil, nil, false
	}
	mac, err := base64.RawURLEncoding.DecodeString(macB64)
	if err != nil || len(mac) != 16 {
		return uuid.Nil, nil, false
	}
	return id, mac, true
}

// verifyQuoteMAC checks mac for the stored quote's owner and expiry.
func verifyQuoteMAC(key []byte, id, userID uuid.UUID, expiresAt time.Time, mac []byte) bool {
	return auth.EqualMAC(mac, quoteMAC(key, id, userID, expiresAt))
}
