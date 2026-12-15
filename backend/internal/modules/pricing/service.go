package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// Cart limits (schema QuoteLineInput, register row 57).
const (
	maxLines       = 50
	maxQuantity    = 20
	maxAddons      = 30
	maxNoteRunes   = 140
	timestampMilli = "2006-01-02T15:04:05.000Z07:00"
)

func service_[T any](deps *app.Deps, key string) (T, error) {
	v, ok := deps.Service(key).(T)
	if !ok {
		var zero T
		return zero, apperr.Unavailable("", "Service unavailable.")
	}
	return v, nil
}

func fieldErr(field, code, detail string) apperr.FieldError {
	return apperr.FieldError{Field: field, Code: code, Detail: detail}
}

// validate checks the request shape. Problems with what the cart holds are issues, not errors.
func validate(req QuoteRequest) error {
	if len(req.Lines) == 0 {
		return apperr.Unprocessable(apperr.CodeCartEmpty, "Your cart is empty.")
	}
	if len(req.Lines) > maxLines {
		return apperr.Unprocessable(apperr.CodeCartTooLarge, fmt.Sprintf("A cart can have at most %d lines.", maxLines))
	}
	var fields []apperr.FieldError
	if req.RestaurantID == uuid.Nil {
		fields = append(fields, fieldErr("restaurantId", "REQUIRED", "is required"))
	}
	switch req.PaymentMethod {
	case MethodOnline, MethodCOD:
	default:
		fields = append(fields, fieldErr("paymentMethod", "INVALID_ENUM", "must be ONLINE or COD"))
	}
	switch {
	case req.AddressID != uuid.Nil && req.Location != nil:
		fields = append(fields, fieldErr("location", "NOT_ALLOWED", "give addressId or location, not both"))
	case req.AddressID == uuid.Nil && req.Location == nil:
		fields = append(fields, fieldErr("addressId", "REQUIRED", "addressId or location is required"))
	}
	if req.CouponCode != "" && !couponPattern(req.CouponCode) {
		fields = append(fields, fieldErr("couponCode", "INVALID_FORMAT", "4–24 letters or digits"))
	}
	for i, l := range req.Lines {
		p := fmt.Sprintf("lines[%d].", i)
		if l.MenuItemID == uuid.Nil {
			fields = append(fields, fieldErr(p+"menuItemId", "REQUIRED", "is required"))
		}
		if l.Quantity < 1 || l.Quantity > maxQuantity {
			fields = append(fields, fieldErr(p+"quantity", "OUT_OF_RANGE", fmt.Sprintf("1–%d", maxQuantity)))
		}
		if len(l.AddonIDs) > maxAddons {
			fields = append(fields, fieldErr(p+"addonIds", "TOO_MANY", fmt.Sprintf("at most %d", maxAddons)))
		}
		if l.Note != nil && len([]rune(*l.Note)) > maxNoteRunes {
			fields = append(fields, fieldErr(p+"note", "TOO_LONG", fmt.Sprintf("at most %d characters", maxNoteRunes)))
		}
	}
	if len(fields) > 0 {
		return apperr.Validation(fields...)
	}
	if req.Location != nil && !req.Location.Valid() {
		return apperr.BadRequest(apperr.CodeInvalidLocation, "Location is not valid.")
	}
	return nil
}

func couponPattern(code string) bool {
	if len(code) < 4 || len(code) > 24 {
		return false
	}
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// withinRadius is the serviceability distance check: straight-line metres against the smaller of
// the outlet's radius and the fee config's cap, inclusive (R18, doc 16 §3.1).
func withinRadius(straightM, restaurantRadiusM, maxServiceableM int) bool {
	return straightM <= min(restaurantRadiusM, maxServiceableM)
}

// display picks the name in locale, falling back to the default name (R17).
func display(name string, i18n map[string]string, locale string) string {
	if v := i18n[locale]; v != "" {
		return v
	}
	return name
}

func (s *service) Quote(ctx context.Context, req QuoteRequest) (Quote, error) {
	return s.quote(ctx, req, true)
}

// Reprice prices the stored cart again for the same address and payment method.
func (s *service) Reprice(ctx context.Context, q OrderQuote, locale string, store bool) (Quote, error) {
	return s.quote(ctx, QuoteRequest{
		UserID: q.UserID, RestaurantID: q.RestaurantID, AddressID: q.AddressID, Lines: q.Input,
		PaymentMethod: q.PaymentMethod, CouponCode: q.CouponCode, Locale: locale,
	}, store)
}

// quote prices a cart. With persist false a signed-in cart is priced and judged orderable but not
// stored.
func (s *service) quote(ctx context.Context, req QuoteRequest, persist bool) (Quote, error) {
	if err := validate(req); err != nil {
		return Quote{}, err
	}
	if req.Locale != "te" {
		req.Locale = "en"
	}
	now := s.deps.Clock.Now()
	preview := req.AddressID == uuid.Nil

	var drop pgeo.Point
	if preview {
		drop = *req.Location
	} else {
		if req.UserID == uuid.Nil {
			return Quote{}, apperr.Unauthenticated(apperr.CodeUnauthenticated, "Sign in to use a saved address.")
		}
		us, err := service_[users.Service](s.deps, app.ServiceUsers)
		if err != nil {
			return Quote{}, err
		}
		addr, err := us.Address(ctx, req.UserID, req.AddressID)
		if err != nil {
			return Quote{}, err
		}
		drop = pgeo.Point{Lat: addr.Lat, Lng: addr.Lng}
	}

	gs, err := service_[geo.Service](s.deps, app.ServiceGeo)
	if err != nil {
		return Quote{}, err
	}
	cov, err := gs.Resolve(ctx, drop)
	if err != nil {
		return Quote{}, err
	}
	switch cov.Status {
	case geo.StatusOutsideService:
		return Quote{}, apperr.Unprocessable(apperr.CodeOutsideServiceArea, "We don't deliver here yet.")
	case geo.StatusCityNotLive:
		return Quote{}, apperr.Unprocessable(apperr.CodeCityNotLive, "We are not live in this city yet.")
	case geo.StatusZonePaused:
		e := apperr.Unprocessable(apperr.CodeZonePaused, "Deliveries to this area are paused right now.")
		if m := cov.View(req.Locale).Message; m != nil {
			e = e.With("message", *m)
		}
		return Quote{}, e
	}
	if cov.Fees == nil {
		return Quote{}, apperr.Unavailable("", "Delivery pricing is not configured for this area.")
	}

	cs, err := service_[catalog.Service](s.deps, app.ServiceCatalog)
	if err != nil {
		return Quote{}, err
	}
	itemIDs := make([]uuid.UUID, 0, len(req.Lines))
	for _, l := range req.Lines {
		itemIDs = append(itemIDs, l.MenuItemID)
	}
	pm, err := cs.PricingMenu(ctx, req.RestaurantID, itemIDs)
	if err != nil {
		return Quote{}, err
	}
	straight := pgeo.StraightM(pm.Location, drop)
	if pm.CityID != cov.CityID || !withinRadius(straight, pm.MaxRadiusM, cov.Fees.MaxServiceableRadiusM) {
		return Quote{}, apperr.Unprocessable(apperr.CodeTooFar, "This restaurant doesn't deliver to this address.")
	}
	switch {
	case pm.ZonePaused:
		return Quote{}, apperr.Unprocessable(apperr.CodeRestaurantZonePaused, "This restaurant isn't delivering right now.")
	case pm.Availability == catalog.AvailPaused:
		return Quote{}, apperr.Unprocessable(apperr.CodeRestaurantPaused, "This restaurant is not accepting orders right now.")
	case pm.Availability == catalog.AvailClosed:
		e := apperr.Unprocessable(apperr.CodeRestaurantClosed, "This restaurant is closed right now.")
		if pm.OpensAt != nil {
			e = e.With("opensAt", *pm.OpensAt)
		}
		return Quote{}, e
	}
	road := pgeo.RoadM(straight, cov.Fees.RoadFactorMilli)

	fc, err := s.loadFeeConfig(ctx, cov.Fees.ID)
	if err != nil {
		return Quote{}, err
	}
	taxes, err := s.loadTaxRules(ctx, now)
	if err != nil {
		return Quote{}, err
	}

	priced, engineLines, issues, err := resolveLines(pm, req.Lines, req.Locale)
	if err != nil {
		return Quote{}, err
	}
	res, err := Price(EngineInput{
		Lines: engineLines, PackagingMode: pm.PackagingMode, PackagingPerOrderPaise: pm.PackagingPerOrderPaise,
		Fees: fc.FeeParams, Taxes: taxes, RoadM: road,
	})
	if errors.Is(err, errNoSlab) {
		// Serviceable but outside every slab: the fee config is broken (doc 16 §6.1).
		s.deps.Logger.ErrorContext(ctx, "pricing.fee_config.no_slab", "fee_config_id", cov.Fees.ID, "road_m", road)
		return Quote{}, apperr.Internal(err)
	}
	if err != nil {
		return Quote{}, err
	}

	if pm.MinOrderPaise > 0 && res.ItemTotal < pm.MinOrderPaise {
		issues = append(issues, newIssue(IssueMinOrderNotMet, true, nil, req.Locale, map[string]any{
			"minOrderPaise": pm.MinOrderPaise, "addMorePaise": pm.MinOrderPaise - res.ItemTotal}))
	}
	// The advice to add more makes no sense while every line has a problem to fix first.
	if res.SmallCartFee > 0 && res.ItemTotal > 0 {
		issues = append(issues, newIssue(IssueSmallCartFeeApplies, false, nil, req.Locale, map[string]any{
			"addMorePaise": fc.SmallCartThresholdPaise - res.ItemTotal, "feePaise": res.SmallCartFee}))
	}

	options, err := s.paymentOptions(ctx, req.UserID, fc, res.Payable, req.Locale)
	if err != nil {
		return Quote{}, err
	}
	for _, o := range options.list {
		if o.Method == req.PaymentMethod && !o.Available {
			issues = append(issues, options.issues[o.Method])
		}
	}

	lo, hi := cov.Fees.ETARange(pm.PrepMin, road, now.In(cov.Timezone))
	expires := now.Add(QuoteTTL).Truncate(time.Millisecond)
	q := Quote{
		ExpiresAt: expires.UTC().Format(timestampMilli), RestaurantID: pm.RestaurantID, MenuVersion: pm.MenuVersion,
		Lines: priced, DistanceM: road, ETA: ETA{MinMinutes: lo, MaxMinutes: hi}, PaymentOptions: options.list,
		Issues: issues, Bill: Bill{Lines: []BillLine{}, Payable: money.INR(money.Paise(res.Payable)), Savings: money.INR(0)},
	}
	for _, c := range res.Charges {
		bl := BillLine{Component: c.Component, Label: Label(c, req.Locale, road), Amount: money.INR(money.Paise(c.Amount)),
			IsIncluded: c.Included}
		if c.Component == CompTax {
			bl.Tax = &TaxDetail{Type: c.TaxType, RateBps: c.RateBps, TaxedComponent: c.Taxed}
		}
		q.Bill.Lines = append(q.Bill.Lines, bl)
	}
	if req.CouponCode != "" {
		q.Coupon = &CouponResult{Code: req.CouponCode, Status: "NOT_APPLICABLE",
			Message: issueMessage(IssueCouponNotApplicable, req.Locale, nil)}
	}
	blocked := false
	for _, is := range issues {
		blocked = blocked || is.Blocking
	}
	if preview {
		return q, nil
	}

	q.IsOrderable = !blocked
	if !persist {
		return q, nil
	}
	id := s.deps.IDs.NewID()
	row := storedQuoteRow{
		id: id, userID: req.UserID, cityID: cov.CityID, restaurantID: pm.RestaurantID, zoneID: cov.ZoneID,
		addressID: req.AddressID, feeConfigID: cov.Fees.ID, menuVersion: pm.MenuVersion, paymentMethod: req.PaymentMethod,
		couponCode: req.CouponCode, straightM: straight, roadM: road, etaMin: lo, etaMax: hi, totalPaise: res.Payable,
		orderable: q.IsOrderable, expiresAt: expires, createdAt: now,
	}
	if row.inputLines, row.inputHash, err = canonicalInput(req); err != nil {
		return Quote{}, err
	}
	if row.pricedLines, err = json.Marshal(storedLines(priced, engineLines)); err != nil {
		return Quote{}, err
	}
	if row.charges, err = json.Marshal(res.Charges); err != nil {
		return Quote{}, err
	}
	if row.issues, err = json.Marshal(issues); err != nil {
		return Quote{}, err
	}
	if err := s.insertQuote(ctx, row); err != nil {
		return Quote{}, err
	}
	token := signQuoteID(s.signKey, id, req.UserID, expires)
	q.QuoteID = &token
	return q, nil
}

// canonicalInput returns the cart as sent (add-on lists never null) and a hash of the whole
// request that a client can use to recognise the same cart.
func canonicalInput(req QuoteRequest) (lines, hash []byte, err error) {
	in := make([]QuoteLineInput, len(req.Lines))
	for i, l := range req.Lines {
		if l.AddonIDs == nil {
			l.AddonIDs = []uuid.UUID{}
		}
		in[i] = l
	}
	lines, err = json.Marshal(in)
	if err != nil {
		return nil, nil, err
	}
	all, err := json.Marshal(struct {
		RestaurantID  uuid.UUID        `json:"restaurantId"`
		AddressID     uuid.UUID        `json:"addressId"`
		PaymentMethod string           `json:"paymentMethod"`
		CouponCode    string           `json:"couponCode"`
		Lines         []QuoteLineInput `json:"lines"`
	}{req.RestaurantID, req.AddressID, req.PaymentMethod, req.CouponCode, in})
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(all)
	return lines, sum[:], nil
}

func storedLines(lines []QuoteLine, eng []EngineLine) []OrderLine {
	out := make([]OrderLine, len(lines))
	for i, l := range lines {
		out[i] = OrderLine{QuoteLine: l, PackagingPaise: eng[i].PackagingPaise, Billed: !eng[i].Excluded}
	}
	return out
}

func newIssue(code string, blocking bool, lineNo *int, locale string, params map[string]any) Issue {
	return Issue{Code: code, Blocking: blocking, LineNo: lineNo, Message: issueMessage(code, locale, params), Params: params}
}

// resolveLines prices each cart line against the menu. A line the customer must fix gets one
// blocking issue and is excluded from the bill. An id that is not this restaurant's item is a
// malformed request.
func resolveLines(pm catalog.PricingMenu, in []QuoteLineInput, locale string) ([]QuoteLine, []EngineLine, []Issue, error) {
	lines := make([]QuoteLine, 0, len(in))
	eng := make([]EngineLine, 0, len(in))
	issues := []Issue{}
	var fields []apperr.FieldError
	for i, l := range in {
		it, ok := pm.Items[l.MenuItemID]
		if !ok {
			fields = append(fields, fieldErr(fmt.Sprintf("lines[%d].menuItemId", i), "NOT_FOUND", "is not on this restaurant's menu"))
			continue
		}
		lineNo := i + 1
		ql := QuoteLine{
			LineNo: lineNo, MenuItemID: it.ID, Name: display(it.Name, it.NameI18n, locale), NameI18n: it.NameI18n,
			VegType: it.VegType, Quantity: l.Quantity, Addons: []QuoteAddon{}, Available: true,
		}
		unavailable := !it.Listed || !it.IsAvailable
		invalid := false
		unit, packaging := it.Price.AmountPaise, it.Packaging.AmountPaise

		if len(it.Variants) > 0 {
			var v *catalog.ItemVariant
			for j := range it.Variants {
				if (l.VariantID == nil && it.Variants[j].IsDefault) || (l.VariantID != nil && it.Variants[j].ID == *l.VariantID) {
					v = &it.Variants[j]
				}
			}
			switch {
			case v == nil && l.VariantID == nil:
				invalid = true // no size chosen and no default to fall back on
			case v == nil:
				unavailable = true // the size was withdrawn from the menu
			default:
				id, name := v.ID, display(v.Name, v.NameI18n, locale)
				ql.VariantID, ql.VariantName = &id, &name
				unit = v.Price.AmountPaise
				if p, ok := it.VariantPackagingPaise[v.ID]; ok {
					packaging = p
				}
				unavailable = unavailable || !v.IsAvailable
			}
		} else if l.VariantID != nil && it.Listed {
			invalid = true
		}

		// Add-ons: each must belong to one of the item's groups, once, within the group's limits.
		type choice struct {
			group *catalog.AddonGroup
			addon catalog.Addon
		}
		offered := map[uuid.UUID]choice{}
		for gi := range it.AddonGroups {
			g := &it.AddonGroups[gi]
			for _, a := range g.Addons {
				offered[a.ID] = choice{g, a}
			}
		}
		perGroup := map[uuid.UUID]int{}
		seen := map[uuid.UUID]bool{}
		for _, aid := range l.AddonIDs {
			c, ok := offered[aid]
			if !ok || seen[aid] {
				invalid = true
				continue
			}
			unavailable = unavailable || !c.addon.IsAvailable
			seen[aid] = true
			perGroup[c.group.ID]++
			unit += c.addon.Price.AmountPaise
			ql.Addons = append(ql.Addons, QuoteAddon{AddonID: aid, Name: display(c.addon.Name, c.addon.NameI18n, locale), Price: c.addon.Price})
		}
		for _, g := range it.AddonGroups {
			if n := perGroup[g.ID]; n < g.MinSelect || n > g.MaxSelect {
				invalid = true
			}
		}

		ql.UnitPrice = money.INR(money.Paise(unit))
		ql.LineTotal = money.INR(money.Paise(unit * int64(l.Quantity)))
		ql.Available = !unavailable
		switch {
		case unavailable:
			issues = append(issues, newIssue(IssueItemUnavailable, true, &lineNo, locale, nil))
		case invalid:
			issues = append(issues, newIssue(IssueAddonSelectionInvalid, true, &lineNo, locale, nil))
		}
		lines = append(lines, ql)
		eng = append(eng, EngineLine{UnitPaise: unit, PackagingPaise: packaging, Quantity: l.Quantity, Excluded: unavailable || invalid})
	}
	if len(fields) > 0 {
		return nil, nil, nil, apperr.Validation(fields...)
	}
	return lines, eng, issues, nil
}

type paymentChoice struct {
	list   []PaymentOption
	issues map[string]Issue
}

// paymentOptions decides which methods the cart can be paid with. COD follows R5/R6: the city
// flag, the customer's COD standing and the per-order cap (lower on a first order). A guest is
// treated as a first-time customer, since most are.
func (s *service) paymentOptions(ctx context.Context, userID uuid.UUID, fc feeConfig, payable int64, locale string) (paymentChoice, error) {
	standing := users.CODStanding{FirstOrder: true}
	if userID != uuid.Nil {
		us, err := service_[users.Service](s.deps, app.ServiceUsers)
		if err != nil {
			return paymentChoice{}, err
		}
		if standing, err = us.CODStanding(ctx, userID); err != nil {
			return paymentChoice{}, err
		}
	}
	limit := fc.CODMaxOrderPaise
	if standing.FirstOrder {
		limit = min(limit, fc.CODFirstOrderMaxPaise)
	}
	var reason string
	var params map[string]any
	switch {
	case !fc.CODEnabled:
		reason = IssueCODNotAvailable
	case standing.Disabled:
		reason = IssueCODDisabledForCustomer
	case payable > limit:
		reason, params = IssueCODLimitExceeded, map[string]any{"limitPaise": limit}
	}
	out := paymentChoice{
		list:   []PaymentOption{{Method: MethodOnline, Available: true}, {Method: MethodCOD, Available: reason == ""}},
		issues: map[string]Issue{},
	}
	if reason != "" {
		out.list[1].ReasonCode = &reason
		out.issues[MethodCOD] = newIssue(reason, true, nil, locale, params)
	}
	return out, nil
}
