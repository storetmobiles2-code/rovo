package pricing

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

func TestQuoteToken(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	id, user, other := uuid.New(), uuid.New(), uuid.New()
	exp := time.Date(2026, 12, 14, 10, 30, 0, 123e6, time.UTC)
	tok := signQuoteID(key, id, user, exp)
	if !strings.HasPrefix(tok, "q1.") {
		t.Fatalf("token %q", tok)
	}
	gotID, mac, ok := parseQuoteID(tok)
	if !ok || gotID != id {
		t.Fatalf("parse = %v %v", gotID, ok)
	}
	if !verifyQuoteMAC(key, id, user, exp, mac) {
		t.Fatal("own token does not verify")
	}
	for name, bad := range map[string]bool{
		"other user":  verifyQuoteMAC(key, id, other, exp, mac),
		"other id":    verifyQuoteMAC(key, other, user, exp, mac),
		"other exp":   verifyQuoteMAC(key, id, user, exp.Add(time.Millisecond), mac),
		"other key":   verifyQuoteMAC([]byte("another key of thirty-two bytes!"), id, user, exp, mac),
		"flipped mac": verifyQuoteMAC(key, id, user, exp, append([]byte{mac[0] ^ 1}, mac[1:]...)),
	} {
		if bad {
			t.Errorf("%s verifies", name)
		}
	}
	for _, s := range []string{"", "q1.", "q2." + tok[3:], tok + "x", "q1.zz" + tok[5:], strings.Replace(tok, ".", "", 1)} {
		if _, _, ok := parseQuoteID(s); ok {
			t.Errorf("parse(%q) ok", s)
		}
	}
}

func TestLabels(t *testing.T) {
	cases := []struct {
		c      Charge
		locale string
		want   string
	}{
		{Charge{Component: CompItemTotal}, "en", "Item total"},
		{Charge{Component: CompDeliveryFee}, "en", "Delivery fee (2.6 km)"},
		{Charge{Component: CompDeliveryFee}, "te", "డెలివరీ ఛార్జీ (2.6 కి.మీ.)"},
		{Charge{Component: CompTax, TaxType: "CGST", RateBps: 250, Taxed: CompItemTotal}, "en", "CGST 2.5% on food & packaging"},
		{Charge{Component: CompTax, TaxType: "SGST", RateBps: 900, Taxed: CompDeliveryFee, Included: true}, "en", "incl. SGST 9% on delivery"},
		{Charge{Component: CompTax, TaxType: "SGST", RateBps: 900, Taxed: CompDeliveryFee, Included: true}, "te", "డెలివరీపై SGST 9% కలిపి"},
		{Charge{Component: CompRoundOff}, "te", "రౌండ్ ఆఫ్"},
		{Charge{Component: CompSmallCartFee}, "xx", "Small cart fee"},
	}
	for _, c := range cases {
		if got := Label(c.c, c.locale, 2550); got != c.want {
			t.Errorf("Label(%v, %s) = %q, want %q", c.c, c.locale, got, c.want)
		}
	}
	for m, want := range map[int]string{0: "0.0", 49: "0.0", 50: "0.1", 2549: "2.5", 2550: "2.6", 9999: "10.0"} {
		if got := km(m); got != want {
			t.Errorf("km(%d) = %q, want %q", m, got, want)
		}
	}
	msg := issueMessage(IssueSmallCartFeeApplies, "en", map[string]any{"addMorePaise": int64(2900), "feePaise": int64(1500)})
	if msg != "Add ₹29 more to avoid the ₹15 small cart fee." {
		t.Errorf("small cart message %q", msg)
	}
	for _, code := range []string{IssueItemUnavailable, IssueAddonSelectionInvalid, IssueCouponNotApplicable,
		IssueCODNotAvailable, IssueCODDisabledForCustomer, IssueCODLimitExceeded, IssueMinOrderNotMet, IssueSmallCartFeeApplies} {
		for _, l := range []string{"en", "te"} {
			if issueMessage(code, l, map[string]any{}) == "" {
				t.Errorf("no %s message for %s", l, code)
			}
		}
	}
}

func TestWithinRadius(t *testing.T) {
	for _, c := range []struct {
		straight, restaurant, max int
		want                      bool
	}{
		{7000, 7000, 7000, true}, {7001, 7000, 7000, false}, {3000, 3000, 7000, true}, {3001, 3000, 7000, false},
		{6000, 8000, 6000, true}, {6001, 8000, 6000, false},
	} {
		if got := withinRadius(c.straight, c.restaurant, c.max); got != c.want {
			t.Errorf("withinRadius(%d, %d, %d) = %v", c.straight, c.restaurant, c.max, got)
		}
	}
}

func TestValidate(t *testing.T) {
	line := QuoteLineInput{MenuItemID: uuid.New(), Quantity: 1}
	ok := QuoteRequest{RestaurantID: uuid.New(), Location: &pgeo.Point{Lat: 16.7, Lng: 78}, PaymentMethod: MethodOnline,
		Lines: []QuoteLineInput{line}}
	if err := validate(ok); err != nil {
		t.Fatalf("valid request: %v", err)
	}
	note := strings.Repeat("ఆ", 141)
	cases := map[string]struct {
		mut  func(*QuoteRequest)
		code string
	}{
		"empty":       {func(r *QuoteRequest) { r.Lines = nil }, apperr.CodeCartEmpty},
		"too large":   {func(r *QuoteRequest) { r.Lines = make([]QuoteLineInput, 51) }, apperr.CodeCartTooLarge},
		"no place":    {func(r *QuoteRequest) { r.Location = nil }, apperr.CodeValidationFailed},
		"both places": {func(r *QuoteRequest) { r.AddressID = uuid.New() }, apperr.CodeValidationFailed},
		"method":      {func(r *QuoteRequest) { r.PaymentMethod = "UPI" }, apperr.CodeValidationFailed},
		"qty 0":       {func(r *QuoteRequest) { r.Lines = []QuoteLineInput{{MenuItemID: line.MenuItemID}} }, apperr.CodeValidationFailed},
		"qty 21":      {func(r *QuoteRequest) { r.Lines = []QuoteLineInput{{MenuItemID: line.MenuItemID, Quantity: 21}} }, apperr.CodeValidationFailed},
		"long note": {func(r *QuoteRequest) {
			r.Lines = []QuoteLineInput{{MenuItemID: line.MenuItemID, Quantity: 1, Note: &note}}
		}, apperr.CodeValidationFailed},
		"coupon chars": {func(r *QuoteRequest) { r.CouponCode = "SAVE-10" }, apperr.CodeValidationFailed},
		"bad point":    {func(r *QuoteRequest) { r.Location = &pgeo.Point{Lat: 91, Lng: 0} }, apperr.CodeInvalidLocation},
	}
	for name, c := range cases {
		r := ok
		c.mut(&r)
		var ae *apperr.Error
		if err := validate(r); !errors.As(err, &ae) || ae.Code != c.code {
			t.Errorf("%s: err = %v, want %s", name, err, c.code)
		}
	}
}

func inr(p int64) money.Money { return money.INR(money.Paise(p)) }

func TestResolveLines(t *testing.T) {
	item, plain, gone := uuid.New(), uuid.New(), uuid.New()
	half, full := uuid.New(), uuid.New()
	extras, drink := uuid.New(), uuid.New()
	raita, salan, egg, soldOut, buttermilk, lassi := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pm := catalog.PricingMenu{Items: map[uuid.UUID]catalog.PricingItem{
		item: {Listed: true, VariantPackagingPaise: map[uuid.UUID]int64{full: 1500}, MenuItem: catalog.MenuItem{
			ID: item, Name: "Chicken Dum Biryani", NameI18n: map[string]string{"te": "చికెన్ దమ్ బిర్యానీ"}, VegType: "NON_VEG",
			Price: inr(15000), Packaging: inr(1000), IsAvailable: true,
			Variants: []catalog.ItemVariant{
				{ID: half, Name: "Half", Price: inr(15000), IsAvailable: true},
				{ID: full, Name: "Full", Price: inr(24000), IsDefault: true, IsAvailable: true},
			},
			AddonGroups: []catalog.AddonGroup{
				{ID: extras, MinSelect: 0, MaxSelect: 2, Addons: []catalog.Addon{
					{ID: raita, Name: "Raita", Price: inr(2000), IsAvailable: true},
					{ID: salan, Name: "Salan", Price: inr(2500), IsAvailable: true},
					{ID: egg, Name: "Egg", Price: inr(1500), IsAvailable: true},
					{ID: soldOut, Name: "Chicken 65", Price: inr(9000)},
				}},
				{ID: drink, MinSelect: 1, MaxSelect: 1, Addons: []catalog.Addon{
					{ID: buttermilk, Name: "Buttermilk", Price: inr(2500), IsAvailable: true},
					{ID: lassi, Name: "Lassi", Price: inr(4500), IsAvailable: true},
				}},
			},
		}},
		plain: {Listed: true, MenuItem: catalog.MenuItem{ID: plain, Name: "Chicken 65", Price: inr(19000), Packaging: inr(500), IsAvailable: true}},
		gone:  {Listed: false, MenuItem: catalog.MenuItem{ID: gone, Name: "Old dish", Price: inr(9000), IsAvailable: true}},
	}}
	ptr := func(id uuid.UUID) *uuid.UUID { return &id }
	in := []QuoteLineInput{
		{MenuItemID: item, AddonIDs: []uuid.UUID{raita, buttermilk}, Quantity: 2},           // default Full: 24000+2000+2500
		{MenuItemID: item, VariantID: ptr(half), AddonIDs: []uuid.UUID{lassi}, Quantity: 1}, // 15000+4500
		{MenuItemID: plain, Quantity: 3},
		{MenuItemID: item, AddonIDs: []uuid.UUID{raita, salan, egg, lassi}, Quantity: 1}, // extras over max
		{MenuItemID: item, Quantity: 1},                                                  // drink under min
		{MenuItemID: item, AddonIDs: []uuid.UUID{raita, raita, lassi}, Quantity: 1},      // duplicate
		{MenuItemID: item, AddonIDs: []uuid.UUID{soldOut, lassi}, Quantity: 1},           // add-on sold out
		{MenuItemID: gone, Quantity: 1},                                                  // unlisted
		{MenuItemID: plain, VariantID: ptr(half), Quantity: 1},                           // variant of another item
		{MenuItemID: item, VariantID: ptr(uuid.New()), AddonIDs: []uuid.UUID{lassi}, Quantity: 1},
	}
	lines, eng, issues, err := resolveLines(pm, in, "te")
	if err != nil {
		t.Fatal(err)
	}
	if lines[0].Name != "చికెన్ దమ్ బిర్యానీ" || *lines[0].VariantName != "Full" || lines[0].UnitPrice.AmountPaise != 28500 ||
		lines[0].LineTotal.AmountPaise != 57000 || eng[0].PackagingPaise != 1500 || eng[0].Excluded {
		t.Errorf("line 1 = %+v %+v", lines[0], eng[0])
	}
	if lines[1].UnitPrice.AmountPaise != 19500 || eng[1].PackagingPaise != 1000 {
		t.Errorf("line 2 = %+v %+v", lines[1], eng[1])
	}
	if lines[2].Name != "Chicken 65" || eng[2].UnitPaise != 19000 || eng[2].PackagingPaise != 500 || lines[2].Addons == nil {
		t.Errorf("line 3 = %+v %+v", lines[2], eng[2])
	}
	want := map[int]string{4: IssueAddonSelectionInvalid, 5: IssueAddonSelectionInvalid, 6: IssueAddonSelectionInvalid,
		7: IssueItemUnavailable, 8: IssueItemUnavailable, 9: IssueAddonSelectionInvalid, 10: IssueItemUnavailable}
	if len(issues) != len(want) {
		t.Fatalf("issues = %+v", issues)
	}
	for _, is := range issues {
		if want[*is.LineNo] != is.Code || !is.Blocking || is.Message == "" {
			t.Errorf("issue %+v, want %s", is, want[*is.LineNo])
		}
		if !eng[*is.LineNo-1].Excluded {
			t.Errorf("line %d with an issue is billed", *is.LineNo)
		}
	}
	if lines[6].Available || lines[7].Available || !lines[3].Available {
		t.Errorf("availability flags wrong")
	}

	_, _, _, err = resolveLines(pm, []QuoteLineInput{{MenuItemID: uuid.New(), Quantity: 1}}, "en")
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Errorf("foreign item: %v", err)
	}
}
