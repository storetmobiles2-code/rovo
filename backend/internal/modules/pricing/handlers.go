package pricing

import (
	"encoding/hex"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// Quote budget: 30 a minute per signed-in user, per client IP for guests (doc 11 §1.10).
const (
	quoteRateLimit  = 30
	quoteRateWindow = time.Minute
	quoteMaxBody    = 64 << 10
)

func (s *service) registerRoutes(mux *httpx.Mux, deps *app.Deps) {
	h := http.Handler(http.HandlerFunc(s.handleQuote))
	if deps.RateLimit != nil {
		h = httpx.RateLimit(deps.RateLimit, "quote", quoteRateLimit, quoteRateWindow, s.quoteBucket)(h)
	}
	mux.Handle("POST /api/v1/cart/quote", h.ServeHTTP)
}

// quoteBucket names the caller's rate-limit bucket. Guest IPs are keyed by an HMAC so the
// limiter table holds no raw addresses.
func (s *service) quoteBucket(r *http.Request) string {
	if p := httpx.Principal(r); p != nil && p.UserID != uuid.Nil {
		return "quote:u:" + p.UserID.String()
	}
	return "quote:ip:" + hex.EncodeToString(auth.MAC(s.limKey, []byte(httpx.ClientIP(r)))[:16])
}

// quoteBody is schema QuoteRequest.
type quoteBody struct {
	RestaurantID  uuid.UUID        `json:"restaurantId"`
	AddressID     *uuid.UUID       `json:"addressId"`
	Location      *pgeo.Point      `json:"location"`
	Lines         []QuoteLineInput `json:"lines"`
	PaymentMethod string           `json:"paymentMethod"`
	CouponCode    *string          `json:"couponCode"`
}

func (s *service) handleQuote(w http.ResponseWriter, r *http.Request) {
	// The cart is a customer-app concept; other hosts do not expose it.
	if httpx.AudienceFrom(r.Context()) != auth.AudienceCustomer {
		httpx.Error(w, r, apperr.NotFound("Not found."))
		return
	}
	body, err := httpx.DecodeJSON[quoteBody](w, r, quoteMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	req := QuoteRequest{
		RestaurantID: body.RestaurantID, Location: body.Location, Lines: body.Lines,
		PaymentMethod: body.PaymentMethod, Locale: geo.Locale(r),
	}
	if body.AddressID != nil {
		req.AddressID = *body.AddressID
	}
	if body.CouponCode != nil {
		req.CouponCode = *body.CouponCode
	}
	if p := httpx.Principal(r); p != nil {
		req.UserID = p.UserID
	}
	q, err := s.Quote(r.Context(), req)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, q)
}
