package pricing

import (
	"errors"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
)

// The quote engine is a pure function of the cart, the fee config, the tax rules and the road
// distance (doc 20 §4.3). The order, invoice and ledger reuse its numbers, so it never reads the
// clock or the database. Golden tables in testdata pin it to the paisa.

// Packaging modes (restaurants.packaging_mode, BR-FEE-004).
const (
	PackagingPerItem  = "PER_ITEM"
	PackagingPerOrder = "PER_ORDER"
	PackagingNone     = "NONE"
)

// Tax splits (tax_rules.split). Intra-state supply splits a rate into equal CGST and SGST halves.
const (
	SplitCGSTSGST = "CGST_SGST"
	SplitIGST     = "IGST"
)

// errNoSlab means the fee config has no slab for a serviceable distance: a config bug, never a
// guess (doc 16 §6.1).
var errNoSlab = errors.New("pricing: no delivery-fee slab covers the distance")

// EngineLine is one cart line resolved against the menu.
type EngineLine struct {
	UnitPaise      int64 `json:"unitPaise"`      // item or variant price plus add-ons, per unit
	PackagingPaise int64 `json:"packagingPaise"` // per unit, used in PER_ITEM mode
	Quantity       int   `json:"qty"`
	// Excluded lines have a blocking issue: they are shown but not billed.
	Excluded bool `json:"excluded,omitempty"`
}

// FeeParams are the customer-fee columns of the fee config in force.
type FeeParams struct {
	Slabs                     []geo.Slab `json:"slabs"`
	FreeDeliveryMinOrderPaise *int64     `json:"freeDeliveryMinOrderPaise"`
	PlatformFeePaise          int64      `json:"platformFeePaise"`
	SmallCartThresholdPaise   int64      `json:"smallCartThresholdPaise"`
	SmallCartFeePaise         int64      `json:"smallCartFeePaise"`
	RoundToRupee              bool       `json:"roundToRupee"`
}

// TaxRule is a tax_rules row in force for a bill component.
type TaxRule struct {
	Component BillComponent `json:"component"`
	RateBps   int64         `json:"rateBps"`
	Split     string        `json:"split"`
	Inclusive bool          `json:"inclusive"`
}

// EngineInput is everything the engine prices.
type EngineInput struct {
	Lines                  []EngineLine
	PackagingMode          string
	PackagingPerOrderPaise int64
	Fees                   FeeParams
	// Taxes are the rules in force, one per component; a component without a rule is untaxed.
	Taxes []TaxRule
	RoadM int
}

// Charge is one computed bill line before it is labelled.
type Charge struct {
	Component BillComponent `json:"component"`
	Amount    int64         `json:"amountPaise"`
	Included  bool          `json:"included,omitempty"`
	// For TAX lines: the tax type, its rate, the component it taxes and the taxable value.
	TaxType      string        `json:"taxType,omitempty"`
	RateBps      int64         `json:"rateBps,omitempty"`
	Taxed        BillComponent `json:"taxed,omitempty"`
	TaxablePaise int64         `json:"taxablePaise,omitempty"`
}

// EngineResult is the priced bill.
type EngineResult struct {
	ItemTotal    int64
	Packaging    int64
	DeliveryFee  int64
	PlatformFee  int64
	SmallCartFee int64
	RoundOff     int64
	Payable      int64
	Charges      []Charge
}

// Price computes the bill. Line order follows BR-FEE-008: item total, packaging, GST on food and
// packaging, delivery fee, platform fee, small-cart fee, round-off; each fee is followed by its
// "incl." tax lines. Zero packaging, platform-fee, small-cart and round-off lines are left out
// (R59); the item total and the delivery fee are always shown.
func Price(in EngineInput) (EngineResult, error) {
	var r EngineResult
	counted := 0
	for _, l := range in.Lines {
		if l.Excluded {
			continue
		}
		counted++
		qty := int64(l.Quantity)
		r.ItemTotal += l.UnitPaise * qty
		if in.PackagingMode == PackagingPerItem {
			r.Packaging += l.PackagingPaise * qty
		}
	}
	if in.PackagingMode == PackagingPerOrder && counted > 0 {
		r.Packaging = in.PackagingPerOrderPaise
	}

	fee, ok := (&geo.FeeConfig{Slabs: in.Fees.Slabs}).DeliveryFee(in.RoadM)
	if !ok {
		return EngineResult{}, errNoSlab
	}
	if m := in.Fees.FreeDeliveryMinOrderPaise; m != nil && r.ItemTotal >= *m {
		fee = 0
	}
	r.DeliveryFee = fee
	r.PlatformFee = in.Fees.PlatformFeePaise
	// The small-cart fee looks at the item total before any coupon (BR-FEE-003).
	if r.ItemTotal < in.Fees.SmallCartThresholdPaise {
		r.SmallCartFee = in.Fees.SmallCartFeePaise
	}

	rules := map[BillComponent]TaxRule{}
	for _, t := range in.Taxes {
		rules[t.Component] = t
	}

	add := func(c Charge) { r.Charges = append(r.Charges, c) }
	add(Charge{Component: CompItemTotal, Amount: r.ItemTotal})
	if r.Packaging > 0 {
		add(Charge{Component: CompPackaging, Amount: r.Packaging})
	}
	for _, c := range taxCharges(rules, []BillComponent{CompItemTotal, CompPackaging},
		map[BillComponent]int64{CompItemTotal: r.ItemTotal, CompPackaging: r.Packaging}) {
		add(c)
	}
	for _, f := range []struct {
		comp       BillComponent
		amount     int64
		alwaysShow bool
	}{
		{CompDeliveryFee, r.DeliveryFee, true},
		{CompPlatformFee, r.PlatformFee, false},
		{CompSmallCartFee, r.SmallCartFee, false},
	} {
		if f.amount == 0 && !f.alwaysShow {
			continue
		}
		add(Charge{Component: f.comp, Amount: f.amount})
		for _, c := range taxCharges(rules, []BillComponent{f.comp}, map[BillComponent]int64{f.comp: f.amount}) {
			add(c)
		}
	}

	var pre money.Paise
	for _, c := range r.Charges {
		if !c.Included {
			pre += money.Paise(c.Amount)
		}
	}
	r.Payable = int64(pre)
	if in.Fees.RoundToRupee {
		rounded, off := money.RoundToRupee(pre)
		if off != 0 {
			add(Charge{Component: CompRoundOff, Amount: int64(off)})
		}
		r.RoundOff, r.Payable = int64(off), int64(rounded)
	}
	return r, nil
}

// taxCharges returns the tax lines for components that share a bill block. Components with the
// same rate, split and inclusiveness are taxed together on their summed value (GST on food and
// packaging is one 5% charge), so rounding happens once per group, then the tax is split into
// CGST and SGST halves with the odd paisa on CGST.
func taxCharges(rules map[BillComponent]TaxRule, comps []BillComponent, amounts map[BillComponent]int64) []Charge {
	type group struct {
		rule  TaxRule
		first BillComponent
		base  int64
	}
	var groups []*group
	for _, comp := range comps {
		rule, ok := rules[comp]
		if !ok || rule.RateBps <= 0 || amounts[comp] <= 0 {
			continue
		}
		var g *group
		for _, x := range groups {
			if x.rule.RateBps == rule.RateBps && x.rule.Split == rule.Split && x.rule.Inclusive == rule.Inclusive {
				g = x
			}
		}
		if g == nil {
			g = &group{rule: rule, first: comp}
			groups = append(groups, g)
		}
		g.base += amounts[comp]
	}

	var out []Charge
	for _, g := range groups {
		var tax, taxable money.Paise
		if g.rule.Inclusive {
			taxable, tax = money.InclusiveTax(money.Paise(g.base), g.rule.RateBps)
		} else {
			taxable, tax = money.Paise(g.base), money.Paise(g.base).MulBps(g.rule.RateBps)
		}
		if tax == 0 {
			continue
		}
		mk := func(typ string, rate int64, amount money.Paise) Charge {
			return Charge{Component: CompTax, Amount: int64(amount), Included: g.rule.Inclusive, TaxType: typ,
				RateBps: rate, Taxed: g.first, TaxablePaise: int64(taxable)}
		}
		if g.rule.Split == SplitIGST {
			out = append(out, mk("IGST", g.rule.RateBps, tax))
			continue
		}
		cgst, sgst := money.SplitHalves(tax)
		out = append(out, mk("CGST", g.rule.RateBps/2, cgst), mk("SGST", g.rule.RateBps/2, sgst))
	}
	return out
}
