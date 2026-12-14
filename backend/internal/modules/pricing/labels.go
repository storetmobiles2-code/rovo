package pricing

import (
	"fmt"
	"strconv"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// Bill labels and issue messages in the two V1 languages. Clients may show their own
// translation of a component or code; these are for display as sent. Telugu text needs review
// by a native speaker before launch (as for the rest of the te catalogue).

type text struct{ en, te string }

func (t text) in(locale string) string {
	if locale == "te" && t.te != "" {
		return t.te
	}
	return t.en
}

var componentLabels = map[BillComponent]text{
	CompItemTotal:    {"Item total", "ఐటమ్‌ల మొత్తం"},
	CompPackaging:    {"Packaging", "ప్యాకేజింగ్"},
	CompDeliveryFee:  {"Delivery fee", "డెలివరీ ఛార్జీ"},
	CompPlatformFee:  {"Platform fee", "ప్లాట్‌ఫామ్ ఫీజు"},
	CompSmallCartFee: {"Small cart fee", "చిన్న ఆర్డర్ ఫీజు"},
	CompRoundOff:     {"Round off", "రౌండ్ ఆఫ్"},
}

// taxedLabels name what a tax line taxes. Food and packaging share one GST charge.
var taxedLabels = map[BillComponent]text{
	CompItemTotal:    {"food & packaging", "ఆహారం & ప్యాకేజింగ్"},
	CompPackaging:    {"packaging", "ప్యాకేజింగ్"},
	CompDeliveryFee:  {"delivery", "డెలివరీ"},
	CompPlatformFee:  {"platform fee", "ప్లాట్‌ఫామ్ ఫీజు"},
	CompSmallCartFee: {"small cart fee", "చిన్న ఆర్డర్ ఫీజు"},
}

// km renders road metres as kilometres with one decimal, rounded half up: 2,800 m → "2.8".
func km(m int) string {
	tenths := (m + 50) / 100
	return strconv.Itoa(tenths/10) + "." + strconv.Itoa(tenths%10)
}

// percent renders basis points as a percentage without trailing zeros: 250 → "2.5", 900 → "9".
func percent(bps int64) string {
	return strconv.FormatFloat(float64(bps)/100, 'f', -1, 64)
}

// Label is the display label of a computed bill line.
func Label(c Charge, locale string, roadM int) string {
	if c.Component == CompTax {
		what := taxedLabels[c.Taxed].in(locale)
		if what == "" {
			what = string(c.Taxed)
		}
		if c.Included {
			if locale == "te" {
				return fmt.Sprintf("%sపై %s %s%% కలిపి", what, c.TaxType, percent(c.RateBps))
			}
			return fmt.Sprintf("incl. %s %s%% on %s", c.TaxType, percent(c.RateBps), what)
		}
		if locale == "te" {
			return fmt.Sprintf("%sపై %s %s%%", what, c.TaxType, percent(c.RateBps))
		}
		return fmt.Sprintf("%s %s%% on %s", c.TaxType, percent(c.RateBps), what)
	}
	l := componentLabels[c.Component].in(locale)
	if c.Component == CompDeliveryFee {
		unit := " km"
		if locale == "te" {
			unit = " కి.మీ."
		}
		return l + " (" + km(roadM) + unit + ")"
	}
	return l
}

var issueMessages = map[string]text{
	IssueItemUnavailable:        {"This item is not available right now. Remove it to continue.", "ఈ ఐటమ్ ఇప్పుడు అందుబాటులో లేదు. కొనసాగడానికి దీన్ని తీసివేయండి."},
	IssueAddonSelectionInvalid:  {"Please check the options chosen for this item.", "ఈ ఐటమ్‌కు ఎంచుకున్న ఎంపికలను సరిచూడండి."},
	IssueCouponNotApplicable:    {"Offers are not available yet.", "ఆఫర్లు ఇంకా అందుబాటులో లేవు."},
	IssueCODNotAvailable:        {"Cash on delivery is not available here.", "ఇక్కడ క్యాష్ ఆన్ డెలివరీ అందుబాటులో లేదు."},
	IssueCODDisabledForCustomer: {"Cash on delivery is not available on your account. Please pay online.", "మీ ఖాతాకు క్యాష్ ఆన్ డెలివరీ అందుబాటులో లేదు. దయచేసి ఆన్‌లైన్‌లో చెల్లించండి."},
}

// issueMessage returns the localised message for code; the amount-bearing codes format theirs.
func issueMessage(code, locale string, params map[string]any) string {
	amount := func(key string) string {
		if v, ok := params[key].(int64); ok {
			return money.Format(money.Paise(v), true)
		}
		return ""
	}
	switch code {
	case IssueSmallCartFeeApplies:
		if locale == "te" {
			return fmt.Sprintf("%s చిన్న ఆర్డర్ ఫీజు తప్పించుకోవడానికి మరో %s జోడించండి.", amount("feePaise"), amount("addMorePaise"))
		}
		return fmt.Sprintf("Add %s more to avoid the %s small cart fee.", amount("addMorePaise"), amount("feePaise"))
	case IssueMinOrderNotMet:
		if locale == "te" {
			return fmt.Sprintf("కనీస ఆర్డర్ %s. మరో %s జోడించండి.", amount("minOrderPaise"), amount("addMorePaise"))
		}
		return fmt.Sprintf("The minimum order is %s. Add %s more.", amount("minOrderPaise"), amount("addMorePaise"))
	case IssueCODLimitExceeded:
		if locale == "te" {
			return fmt.Sprintf("%s కంటే ఎక్కువ ఆర్డర్లకు క్యాష్ ఆన్ డెలివరీ లేదు. దయచేసి ఆన్‌లైన్‌లో చెల్లించండి.", amount("limitPaise"))
		}
		return fmt.Sprintf("Cash on delivery is available for orders up to %s. Please pay online.", amount("limitPaise"))
	}
	return issueMessages[code].in(locale)
}
