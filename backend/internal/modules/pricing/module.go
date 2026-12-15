// Package pricing owns the cart quote (R12): it prices a device cart against the live menu and
// the fee config in force, returns the bill in the order of BR-FEE-008 (item total, packaging,
// GST on food, delivery fee, platform fee, small-cart fee, round-off), the ETA range and the
// payment options, and stores a signed 10-minute price lock for a customer's saved address
// (doc 10 §5.1). Fee lines are GST-inclusive and food is GST-exclusive (R8); fee and tax values
// are data (fee_configs, tax_rules). Zero fee lines, including the platform fee while it is 0
// (R59), are left off the bill. Coupons are M2: a code is answered as not applicable.
package pricing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// Service is the pricing module's public API (charter §5).
type Service interface {
	// Quote prices a device cart. With a saved address it stores the quote and signs its id
	// (10-minute price lock); with only a location it returns an unsigned guest preview.
	Quote(ctx context.Context, req QuoteRequest) (Quote, error)
	// StoredQuote checks a signed quote id for userID (signature, owner, expiry, single use) and
	// returns the stored quote. Order placement (M2) builds on it.
	StoredQuote(ctx context.Context, quoteID string, userID uuid.UUID) (StoredQuote, error)
	// OrderQuote checks a signed quote as StoredQuote does and returns everything order placement
	// copies onto the order: the priced lines, the bill charges and the distances.
	OrderQuote(ctx context.Context, quoteID string, userID uuid.UUID) (OrderQuote, error)
	// Reprice prices a stored cart again at this moment for the same address and payment method,
	// so placement can tell whether the bill changed. With store true the new quote is kept and
	// carries an id the customer can order with; otherwise nothing is stored and it has no id.
	Reprice(ctx context.Context, q OrderQuote, locale string, store bool) (Quote, error)
	// ConsumeQuote marks a quote as used by orderID inside the placement transaction. A quote that
	// was already used answers 409 QUOTE_ALREADY_USED.
	ConsumeQuote(ctx context.Context, tx pgx.Tx, quoteID, orderID uuid.UUID) error
}

// QuoteTTL is how long a stored quote locks its prices (R12).
const QuoteTTL = 10 * time.Minute

// BillComponent is a bill-line type (doc 11 §1.4). There is no surge component (R30).
type BillComponent string

// Bill components.
const (
	CompItemTotal    BillComponent = "ITEM_TOTAL"
	CompPackaging    BillComponent = "PACKAGING"
	CompDeliveryFee  BillComponent = "DELIVERY_FEE"
	CompPlatformFee  BillComponent = "PLATFORM_FEE" // 0 at launch (R59); a zero line is not shown
	CompSmallCartFee BillComponent = "SMALL_CART_FEE"
	CompDiscount     BillComponent = "DISCOUNT"
	CompTax          BillComponent = "TAX"
	CompRoundOff     BillComponent = "ROUND_OFF"
)

// Payment methods.
const (
	MethodOnline = "ONLINE"
	MethodCOD    = "COD"
)

// Issue codes returned in Quote.Issues (item-level and advisory problems answer 200, doc 11).
const (
	IssueItemUnavailable        = "ITEM_UNAVAILABLE"
	IssueAddonSelectionInvalid  = "ADDON_SELECTION_INVALID"
	IssueMinOrderNotMet         = "MIN_ORDER_NOT_MET"
	IssueSmallCartFeeApplies    = "SMALL_CART_FEE_APPLIES"
	IssueCouponNotApplicable    = "COUPON_NOT_APPLICABLE"
	IssueCODNotAvailable        = "COD_NOT_AVAILABLE"
	IssueCODLimitExceeded       = "COD_LIMIT_EXCEEDED"
	IssueCODDisabledForCustomer = "COD_DISABLED_FOR_CUSTOMER"
)

// QuoteRequest is the quote input (schema QuoteRequest) plus the caller.
type QuoteRequest struct {
	// UserID is the signed-in customer; uuid.Nil for a guest.
	UserID       uuid.UUID
	RestaurantID uuid.UUID
	// AddressID asks for an orderable, stored quote; Location asks for a guest preview.
	AddressID     uuid.UUID
	Location      *pgeo.Point
	Lines         []QuoteLineInput
	PaymentMethod string
	CouponCode    string
	// Locale is "en" or "te" for labels, item names and issue messages.
	Locale string
}

// QuoteLineInput is one cart line as the device sends it. No amounts are accepted (SEC-076).
type QuoteLineInput struct {
	MenuItemID uuid.UUID   `json:"menuItemId"`
	VariantID  *uuid.UUID  `json:"variantId"`
	AddonIDs   []uuid.UUID `json:"addonIds"`
	Quantity   int         `json:"quantity"`
	Note       *string     `json:"note"`
}

// Quote is schema Quote.
type Quote struct {
	// QuoteID is "q1.<uuid>.<mac>"; nil for a guest preview, which cannot be ordered.
	QuoteID        *string         `json:"quoteId"`
	ExpiresAt      string          `json:"expiresAt"`
	IsOrderable    bool            `json:"isOrderable"`
	RestaurantID   uuid.UUID       `json:"restaurantId"`
	MenuVersion    int             `json:"menuVersion"`
	Lines          []QuoteLine     `json:"lines"`
	Bill           Bill            `json:"bill"`
	DistanceM      int             `json:"distanceM"`
	ETA            ETA             `json:"eta"`
	Coupon         *CouponResult   `json:"coupon"`
	PaymentOptions []PaymentOption `json:"paymentOptions"`
	Issues         []Issue         `json:"issues"`
}

// QuoteLine is schema QuoteLine: one priced cart line. A line with a blocking issue is shown but
// not billed.
type QuoteLine struct {
	LineNo      int               `json:"lineNo"`
	MenuItemID  uuid.UUID         `json:"menuItemId"`
	VariantID   *uuid.UUID        `json:"variantId"`
	Name        string            `json:"name"`
	NameI18n    map[string]string `json:"nameI18n"`
	VariantName *string           `json:"variantName"`
	Addons      []QuoteAddon      `json:"addons"`
	VegType     string            `json:"vegType"`
	Quantity    int               `json:"quantity"`
	UnitPrice   money.Money       `json:"unitPrice"`
	LineTotal   money.Money       `json:"lineTotal"`
	Available   bool              `json:"available"`
}

// QuoteAddon is a priced add-on on a line.
type QuoteAddon struct {
	AddonID uuid.UUID   `json:"addonId"`
	Name    string      `json:"name"`
	Price   money.Money `json:"price"`
}

// Bill is schema Bill. Payable is the sum of the lines that are not "incl." lines.
type Bill struct {
	Lines   []BillLine  `json:"lines"`
	Payable money.Money `json:"payable"`
	Savings money.Money `json:"savings"`
}

// BillLine is schema BillLine.
type BillLine struct {
	Component  BillComponent `json:"component"`
	Label      string        `json:"label"`
	Amount     money.Money   `json:"amount"`
	IsIncluded bool          `json:"isIncluded"`
	Tax        *TaxDetail    `json:"tax"`
	FundedBy   *string       `json:"fundedBy"`
}

// TaxDetail describes a TAX bill line.
type TaxDetail struct {
	Type           string        `json:"type"` // CGST | SGST | IGST
	RateBps        int64         `json:"rateBps"`
	TaxedComponent BillComponent `json:"taxedComponent"`
}

// ETA is the displayed delivery window in minutes.
type ETA struct {
	MinMinutes int `json:"minMinutes"`
	MaxMinutes int `json:"maxMinutes"`
}

// CouponResult reports what happened to a coupon code.
type CouponResult struct {
	Code     string       `json:"code"`
	Status   string       `json:"status"`
	Discount *money.Money `json:"discount,omitempty"`
	Message  string       `json:"message"`
}

// PaymentOption says whether a payment method can be used for this cart (schema PaymentOption).
type PaymentOption struct {
	Method     string  `json:"method"`
	Available  bool    `json:"available"`
	ReasonCode *string `json:"reasonCode"`
}

// Issue is schema QuoteIssue. A blocking issue makes the quote not orderable.
type Issue struct {
	Code     string         `json:"code"`
	Blocking bool           `json:"blocking"`
	LineNo   *int           `json:"lineNo"`
	Message  string         `json:"message"`
	Params   map[string]any `json:"params,omitempty"`
}

// StoredQuote is a persisted price lock as order placement reads it.
type StoredQuote struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	RestaurantID  uuid.UUID
	AddressID     uuid.UUID
	FeeConfigID   uuid.UUID
	MenuVersion   int
	PaymentMethod string
	TotalPaise    int64
	IsOrderable   bool
	ExpiresAt     time.Time
}

// OrderQuote is a stored quote with what an order copies from it.
type OrderQuote struct {
	StoredQuote
	CityID     uuid.UUID
	ZoneID     uuid.UUID
	CouponCode string
	StraightM  int
	RoadM      int
	ETAMinutes ETA
	Input      []QuoteLineInput
	Lines      []OrderLine
	Charges    []Charge
}

// OrderLine is a priced cart line as the quote stored it. A line that is not Billed had a blocking
// problem and is not part of the order.
type OrderLine struct {
	QuoteLine
	PackagingPaise int64 `json:"packagingPaise"`
	Billed         bool  `json:"billed"`
}

// QuoteSweepArgs deletes stored quotes a day after they expired (doc 10 retention: 24 h).
type QuoteSweepArgs struct{}

// Kind implements queue.JobArgs.
func (QuoteSweepArgs) Kind() string { return "pricing.quote_sweep" }

type service struct {
	deps    *app.Deps
	signKey []byte // HMAC key for quote ids (ROVO_QUOTE_SIGNING_KEY)
	limKey  []byte // HMAC key for guest rate-limit bucket names
}

// New constructs the pricing module.
func New(deps *app.Deps) *app.Module {
	s := &service{deps: deps}
	if deps.Config != nil {
		s.signKey = deps.Config.QuoteSigningKey
		s.limKey = deps.Config.DeriveKey("quote-ip-bucket")
	}
	return &app.Module{Name: app.ServicePricing, Service: Service(s), Routes: s.registerRoutes, Jobs: s.registerJobs}
}
