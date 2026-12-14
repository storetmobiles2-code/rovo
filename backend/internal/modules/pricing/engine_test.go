package pricing

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
)

type goldenFile struct {
	Configs map[string]FeeParams `json:"configs"`
	TaxSets map[string][]TaxRule `json:"taxSets"`
	Cases   []struct {
		Name                   string       `json:"name"`
		Config                 string       `json:"config"`
		Taxes                  string       `json:"taxes"`
		PackagingMode          string       `json:"packagingMode"`
		PackagingPerOrderPaise int64        `json:"packagingPerOrderPaise"`
		RoadM                  int          `json:"roadM"`
		Lines                  []EngineLine `json:"lines"`
		Want                   struct {
			Charges     []string `json:"charges"`
			DeliveryFee *int64   `json:"deliveryFee"`
			Payable     *int64   `json:"payable"`
			Error       string   `json:"error"`
		} `json:"want"`
	} `json:"cases"`
}

// chargeString renders a charge the way the golden file writes it.
func chargeString(c Charge) string {
	if c.Component == CompTax {
		s := fmt.Sprintf("TAX %s %d %s %d", c.TaxType, c.RateBps, c.Taxed, c.Amount)
		if c.Included {
			s += " incl"
		}
		return s
	}
	return fmt.Sprintf("%s %d", c.Component, c.Amount)
}

func TestPriceGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/quote_cases.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Cases) < 20 {
		t.Fatalf("golden file has %d cases, want at least 20", len(g.Cases))
	}
	for _, c := range g.Cases {
		t.Run(c.Name, func(t *testing.T) {
			fees, ok := g.Configs[c.Config]
			if !ok {
				t.Fatalf("unknown config %q", c.Config)
			}
			taxes, ok := g.TaxSets[c.Taxes]
			if !ok {
				t.Fatalf("unknown tax set %q", c.Taxes)
			}
			res, err := Price(EngineInput{Lines: c.Lines, PackagingMode: c.PackagingMode,
				PackagingPerOrderPaise: c.PackagingPerOrderPaise, Fees: fees, Taxes: taxes, RoadM: c.RoadM})
			if c.Want.Error != "" {
				if c.Want.Error != "no_slab" || !errors.Is(err, errNoSlab) {
					t.Fatalf("err = %v, want %s", err, c.Want.Error)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Want.Charges != nil {
				got := make([]string, len(res.Charges))
				for i, ch := range res.Charges {
					got[i] = chargeString(ch)
				}
				if !slices.Equal(got, c.Want.Charges) {
					t.Errorf("charges:\n got %q\nwant %q", got, c.Want.Charges)
				}
			}
			if c.Want.DeliveryFee != nil && res.DeliveryFee != *c.Want.DeliveryFee {
				t.Errorf("delivery fee = %d, want %d", res.DeliveryFee, *c.Want.DeliveryFee)
			}
			if c.Want.Payable != nil && res.Payable != *c.Want.Payable {
				t.Errorf("payable = %d, want %d", res.Payable, *c.Want.Payable)
			}
		})
	}
}

// TestPriceInvariants checks properties that hold for every cart: payable is the sum of the
// lines that are not "incl.", is a whole rupee, the CGST and SGST halves add up to the tax on
// their base, and every fee is followed by its included tax.
func TestPriceInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(20, 43))
	seedTaxes := []TaxRule{
		{Component: CompItemTotal, RateBps: 500, Split: SplitCGSTSGST},
		{Component: CompPackaging, RateBps: 500, Split: SplitCGSTSGST},
		{Component: CompDeliveryFee, RateBps: 1800, Split: SplitCGSTSGST, Inclusive: true},
		{Component: CompPlatformFee, RateBps: 1800, Split: SplitCGSTSGST, Inclusive: true},
		{Component: CompSmallCartFee, RateBps: 1800, Split: SplitCGSTSGST, Inclusive: true},
	}
	var slabs []geo.Slab
	for i := range 5 {
		slabs = append(slabs, geo.Slab{FromM: i * 2000, ToM: (i + 1) * 2000, FeePaise: int64(2000 + i*1000)})
	}
	modes := []string{PackagingPerItem, PackagingPerOrder, PackagingNone}
	for i := range 5000 {
		in := EngineInput{
			PackagingMode: modes[rng.IntN(3)], PackagingPerOrderPaise: rng.Int64N(3000), Taxes: seedTaxes,
			RoadM: rng.IntN(10000),
			Fees: FeeParams{Slabs: slabs, PlatformFeePaise: rng.Int64N(2) * rng.Int64N(1000),
				SmallCartThresholdPaise: 14900, SmallCartFeePaise: 1500, RoundToRupee: true},
		}
		for range 1 + rng.IntN(6) {
			in.Lines = append(in.Lines, EngineLine{UnitPaise: 1 + rng.Int64N(60000), PackagingPaise: rng.Int64N(2000),
				Quantity: 1 + rng.IntN(20), Excluded: rng.IntN(8) == 0})
		}
		res, err := Price(in)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		var sum, taxSum, itemTotal int64
		for _, c := range res.Charges {
			if !c.Included {
				sum += c.Amount
			}
			if c.Component == CompTax && c.Taxed == CompItemTotal {
				taxSum += c.Amount
			}
			if c.Component == CompItemTotal {
				itemTotal = c.Amount
			}
		}
		food := itemTotal + res.Packaging
		if want := (food*500 + 5000) / 10000; taxSum != want {
			t.Fatalf("case %d: food GST %d, want %d on %d", i, taxSum, want, food)
		}
		if sum != res.Payable || res.Payable%100 != 0 || res.Payable <= 0 {
			t.Fatalf("case %d: payable %d, sum of lines %d", i, res.Payable, sum)
		}
		if res.RoundOff < -49 || res.RoundOff > 50 {
			t.Fatalf("case %d: round off %d", i, res.RoundOff)
		}
	}
}
