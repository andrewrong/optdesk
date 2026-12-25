package cashvalue_test

import (
	"encoding/csv"
	"os"
	"reflect"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/cashvalue"
	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// nvda reads the captured company-quarters sample: newest first, an empty field is a missing cell.
func nvda(t *testing.T) []companydataapi.Quarter {
	t.Helper()
	f, err := os.Open("testdata/nvda_quarters.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	r := csv.NewReader(f)
	r.Comma = '|'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []companydataapi.Quarter
	for _, row := range rows[1:] {
		m := map[string]companydataapi.Cell{}
		for i, name := range rows[0] {
			m[name] = companydataapi.Cell{Value: row[i]}
			if row[i] == "" {
				m[name] = companydataapi.Cell{Missing: true, Why: companydataapi.WhyNoFact}
			}
		}
		out = append(out, companydataapi.Quarter{
			Label: row[0], PeriodEnd: contracts.Day(row[1]),
			Revenue: m["revenue"], SharesDiluted: m["shares_diluted"], EPSDiluted: m["eps_diluted"],
			FreeCash: m["free_cash"],
		})
	}
	return out
}

func nvdaInput(t *testing.T) cashvalueapi.Input {
	t.Helper()
	return cashvalueapi.Input{Quarters: nvda(t), Price: "141.83", SIC: "3674"}
}

// near fails unless got is within tol of want.
func near(t *testing.T, name, got, want, tol string) {
	t.Helper()
	g, err := decimal.NewFromString(got)
	if err != nil {
		t.Fatalf("%s = %q, want about %s", name, got, want)
	}
	if g.Sub(decimal.RequireFromString(want)).Abs().GreaterThan(decimal.RequireFromString(tol)) {
		t.Errorf("%s = %s, want %s +- %s", name, got, want, tol)
	}
}

// covers: A1
func TestCashValueNVDASample(t *testing.T) {
	t.Parallel()
	res := cashvalue.Compute(nvdaInput(t))
	if res.State != cashvalueapi.StateOK {
		t.Fatalf("state = %q, reason %q %q", res.State, res.Reason, res.Detail)
	}
	near(t, "conservative", res.Conservative.Value, "98.2", "0.1")
	near(t, "neutral", res.Neutral.Value, "130.3", "0.1")
	near(t, "optimistic", res.Optimistic.Value, "178.2", "0.1")
	near(t, "neutral at 9%", res.NeutralAtLowerRate, "153.1", "0.1")
	near(t, "neutral at 11%", res.NeutralAtHigherRate, "113.2", "0.1")
	near(t, "free cash", res.FreeCash, "148723000000", "0")
	near(t, "shares", res.Shares, "24186000000", "0")
	if len(res.Quarters) != 4 || res.Quarters[0] != "FY2027 Q3" || res.Quarters[3] != "FY2026 Q4" {
		t.Errorf("quarters = %v", res.Quarters)
	}
}

// covers: A2
func TestCashValueImpliedGrowthNVDA(t *testing.T) {
	t.Parallel()
	res := cashvalue.Compute(nvdaInput(t))
	if res.ImpliedState != cashvalueapi.StateOK {
		t.Fatalf("implied state = %q", res.ImpliedState)
	}
	near(t, "implied growth", res.ImpliedGrowth, "0.1415", "0.0005")
}

// covers: A6
func TestCashValueImpliedOutOfRange(t *testing.T) {
	t.Parallel()
	for price, want := range map[string]string{"1000000": cashvalueapi.StateAbove, "0.01": cashvalueapi.StateBelow} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			in := nvdaInput(t)
			in.Price = price
			res := cashvalue.Compute(in)
			if res.ImpliedState != want || res.ImpliedGrowth != "" {
				t.Errorf("implied = %q %q, want %q and no number", res.ImpliedState, res.ImpliedGrowth, want)
			}
		})
	}
}

// withRevenue sets the revenue of each quarter of the latest year and of the year 12 quarters before.
func withRevenue(t *testing.T, recent, old string) cashvalueapi.Input {
	t.Helper()
	in := nvdaInput(t)
	for i := range 4 {
		in.Quarters[i].Revenue = companydataapi.Cell{Value: recent}
		in.Quarters[12+i].Revenue = companydataapi.Cell{Value: old}
	}
	return in
}

// covers: A3
func TestCashValueGrowthTiersClamped(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, recent, old, low, neutral, high string }{
		{"shrinking", "50", "100", "0.0000", "0.0300", "0.1100"},
		{"inside", "1225.043", "1000", "0.0000", "0.0700", "0.1500"},
		{"upper part", "1331", "1000", "0.0300", "0.1000", "0.1800"},
		{"fast", "1000", "100", "0.0500", "0.1200", "0.2000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res := cashvalue.Compute(withRevenue(t, c.recent, c.old))
			got := [3]string{res.Conservative.Growth, res.Neutral.Growth, res.Optimistic.Growth}
			if want := [3]string{c.low, c.neutral, c.high}; got != want {
				t.Errorf("growth = %v, want %v", got, want)
			}
		})
	}
}

// refused fails unless res is the refusal with reason and holds no number.
func refused(t *testing.T, res cashvalueapi.Result, reason string) {
	t.Helper()
	if res.State != cashvalueapi.StateNoValue || res.Reason != reason {
		t.Errorf("state %q reason %q %q, want a refusal %q", res.State, res.Reason, res.Detail, reason)
	}
	res.State, res.Reason, res.Detail = "", "", ""
	if !reflect.DeepEqual(res, cashvalueapi.Result{}) {
		t.Errorf("a refusal holds numbers: %+v", res)
	}
}

// covers: A4
func TestCashValueNotApplicable(t *testing.T) {
	t.Parallel()
	for _, sic := range []string{"6000", "6798", "6799"} {
		in := nvdaInput(t)
		in.SIC = sic
		refused(t, cashvalue.Compute(in), cashvalueapi.ReasonFinancial)
	}
	for _, sic := range []string{"5999", "6800"} {
		in := nvdaInput(t)
		in.SIC = sic
		if res := cashvalue.Compute(in); res.State != cashvalueapi.StateOK {
			t.Errorf("SIC %s: reason %q", sic, res.Reason)
		}
	}
	for _, each := range []string{"0", "-5"} {
		in := nvdaInput(t)
		for i := range 4 {
			in.Quarters[i].FreeCash = companydataapi.Cell{Value: each}
		}
		refused(t, cashvalue.Compute(in), cashvalueapi.ReasonNonPositiveFCF)
	}
}

// covers: A5
func TestCashValueMissingInputs(t *testing.T) {
	t.Parallel()
	missing := companydataapi.Cell{Missing: true, Why: companydataapi.WhyNoFact}
	split := companydataapi.Cell{Missing: true, Why: companydataapi.WhyShareBasisChanged}
	cases := []struct {
		name, reason string
		change       func(*cashvalueapi.Input)
	}{
		{"15 quarters", cashvalueapi.ReasonTooFewQuarters, func(in *cashvalueapi.Input) { in.Quarters = in.Quarters[:15] }},
		{"no quarters", cashvalueapi.ReasonTooFewQuarters, func(in *cashvalueapi.Input) { in.Quarters = nil }},
		{"free cash", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) { in.Quarters[3].FreeCash = missing }},
		{"recent revenue", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) { in.Quarters[0].Revenue = missing }},
		{"old revenue", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) { in.Quarters[15].Revenue = missing }},
		{"old revenue zero", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) {
			for i := 12; i < 16; i++ {
				in.Quarters[i].Revenue = companydataapi.Cell{Value: "0"}
			}
		}},
		{"latest shares", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) { in.Quarters[0].SharesDiluted = missing }},
		{"a quarter left out", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) {
			in.Quarters = append(in.Quarters[:6:6], in.Quarters[7:]...)
		}},
		{"no SIC", cashvalueapi.ReasonMissingCell, func(in *cashvalueapi.Input) { in.SIC = "" }},
		{"split EPS", cashvalueapi.ReasonShareBasis, func(in *cashvalueapi.Input) { in.Quarters[3].EPSDiluted = split }},
		{"shares jump", cashvalueapi.ReasonShareBasis, func(in *cashvalueapi.Input) {
			in.Quarters[2].SharesDiluted = companydataapi.Cell{Value: "2439000000"}
		}},
		{"shares jump across Q4", cashvalueapi.ReasonShareBasis, func(in *cashvalueapi.Input) {
			in.Quarters[0].SharesDiluted = companydataapi.Cell{Value: "40000000000"}
			in.Quarters[1].SharesDiluted = missing
		}},
		{"empty price", cashvalueapi.ReasonBadPrice, func(in *cashvalueapi.Input) { in.Price = "" }},
		{"zero price", cashvalueapi.ReasonBadPrice, func(in *cashvalueapi.Input) { in.Price = "0" }},
		{"text price", cashvalueapi.ReasonBadPrice, func(in *cashvalueapi.Input) { in.Price = "n/a" }},
		{"rate under terminal", cashvalueapi.ReasonBadParams, func(in *cashvalueapi.Input) {
			in.Params = cashvalue.DefaultParams()
			in.Params.DiscountRate = "0.02"
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			in := nvdaInput(t)
			c.change(&in)
			refused(t, cashvalue.Compute(in), c.reason)
		})
	}
}
