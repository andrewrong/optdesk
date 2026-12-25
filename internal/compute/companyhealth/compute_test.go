package companyhealth_test

import (
	"encoding/csv"
	"os"
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// sample reads one captured "|" separated file of testdata as one map per row.
func sample(t *testing.T, name string) []map[string]string {
	t.Helper()
	f, err := os.Open("testdata/" + name)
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
	var out []map[string]string
	for _, row := range rows[1:] {
		m := map[string]string{}
		for i, col := range rows[0] {
			m[col] = row[i]
		}
		out = append(out, m)
	}
	return out
}

// nvda is the captured company: 21 quarters (an empty field is a missing cell) and its balance
// figures. The price is between the neutral value and the fair top.
func nvda(t *testing.T) companyhealthapi.Input {
	t.Helper()
	in := companyhealthapi.Input{
		Price: "141.83", FairTop: "169.46", TreasuryYield: "0.0502", NeutralValue: "130.3", SIC: "3674",
	}
	for _, m := range sample(t, "nvda_quarters.txt") {
		cell := func(col string) companydataapi.Cell {
			if m[col] == "" {
				return companydataapi.Cell{Missing: true, Why: companydataapi.WhyNoFact}
			}
			return companydataapi.Cell{Value: m[col]}
		}
		in.Quarters = append(in.Quarters, companydataapi.Quarter{
			Label: m["label"], PeriodEnd: contracts.Day(m["period_end"]),
			Revenue: cell("revenue"), OperatingIncome: cell("operating_income"), NetIncome: cell("net_income"),
			EPSDiluted: cell("eps_diluted"), SharesDiluted: cell("shares_diluted"), FreeCash: cell("free_cash"),
			Buybacks: cell("buybacks"), Dividends: cell("dividends"), Cash: cell("cash"),
			LongTermDebt: cell("long_term_debt"),
		})
	}
	for _, m := range sample(t, "nvda_balance.txt") {
		b := companyhealthapi.Balance{PeriodEnd: contracts.Day(m["period_end"]), Value: m["value"]}
		if m["concept"] == "Assets" {
			in.Assets = append(in.Assets, b)
		} else {
			in.Equity = append(in.Equity, b)
		}
	}
	return in
}

// item finds one item of the result by its key.
func item(t *testing.T, res companyhealthapi.Result, key string) companyhealthapi.Item {
	t.Helper()
	for _, a := range res.Aspects {
		for _, it := range a.Items {
			if it.Key == key {
				return it
			}
		}
	}
	t.Fatalf("no item %q in %+v", key, res)
	return companyhealthapi.Item{}
}

// counts is "passed/judged" of each aspect.
func counts(res companyhealthapi.Result) map[string][2]int {
	out := map[string][2]int{}
	for _, a := range res.Aspects {
		out[a.Key] = [2]int{a.Passed, a.Judged}
	}
	return out
}

// covers: A1
func TestCompanyHealthNVDASample(t *testing.T) {
	t.Parallel()
	got := counts(companyhealth.Compute(nvda(t)))
	want := map[string][2]int{
		"valuation": {1, 3}, "growth": {3, 4}, "profitability": {2, 3},
		"financial_health": {2, 3}, "shareholder_returns": {3, 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %v, want %v", got, want)
	}
}
