package company_page_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute/cashvalue"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/gonumstats"
	"github.com/andrewrong/optdesk/internal/compute/pepb"
	"github.com/andrewrong/optdesk/internal/compute/valuelines"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/company_page"
	"github.com/andrewrong/optdesk/internal/pages/valuation_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

const today = contracts.Day("2026-12-24")

// table reads a "|" separated sample with a header line into one map per row.
func table(t *testing.T, path string) []map[string]string {
	t.Helper()
	f, err := os.Open(path)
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
	out := []map[string]string{}
	for _, row := range rows[1:] {
		m := map[string]string{}
		for i, name := range rows[0] {
			m[name] = row[i]
		}
		out = append(out, m)
	}
	return out
}

// nvdaQuarters is the captured NVDA sample, newest first.
func nvdaQuarters(t *testing.T) []companydataapi.Quarter {
	t.Helper()
	out := []companydataapi.Quarter{}
	for _, m := range table(t, "testdata/nvda_quarters.txt") {
		c := func(name string) companydataapi.Cell {
			if m[name] == "" {
				return companydataapi.Cell{Missing: true, Why: companydataapi.WhyNoFact}
			}
			return companydataapi.Cell{Value: m[name]}
		}
		out = append(out, companydataapi.Quarter{
			Label: m["label"], PeriodEnd: contracts.Day(m["period_end"]), FilingDate: contracts.Day(m["filed"]),
			Revenue: c("revenue"), OperatingIncome: c("operating_income"), NetIncome: c("net_income"),
			EPSDiluted: c("eps_diluted"), SharesDiluted: c("shares_diluted"),
			OperatingCashFlow: c("operating_cash_flow"), Capex: c("capex"), FreeCash: c("free_cash"),
			Buybacks: c("buybacks"), Dividends: c("dividends"), Cash: c("cash"),
			LongTermDebt: c("long_term_debt"), ShortTermDebt: c("short_term_debt"),
		})
	}
	return out
}

func sdate(t *testing.T, s string) types.SerializableDate {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return types.SerializableDate{Time: d}
}

// nvdaFacts are the balance facts of the sample and the SIC fact.
func nvdaFacts(t *testing.T) []contracts.FundamentalFact {
	t.Helper()
	out := []contracts.FundamentalFact{{Taxonomy: "sec", Concept: "StandardIndustrialClassification", Unit: "sic",
		Value: "3674", PeriodEnd: sdate(t, "2026-12-09"), Filed: sdate(t, "2026-12-09")}}
	for _, m := range table(t, "testdata/nvda_balance.txt") {
		out = append(out, contracts.FundamentalFact{Taxonomy: "us-gaap", Concept: m["concept"], Unit: "USD",
			Value: m["value"], PeriodEnd: sdate(t, m["period_end"]), Filed: sdate(t, "2026-12-09")})
	}
	return out
}

var rows = []underlying.Row{
	{Key: "US:NVDA", Symbol: "NVDA", Name: "英伟达", Market: "US", Currency: "USD", Kind: underlying.KindStock,
		Status: underlying.StatusActive, Issuer: "cik:0001045810"},
	{Key: "US:AAPL", Symbol: "AAPL", Name: "苹果", Market: "US", Currency: "USD", Kind: underlying.KindStock,
		Status: underlying.StatusActive, Issuer: "cik:0000320193"},
	{Key: "JP:7203", Symbol: "7203", Name: "丰田", Market: "JP", Currency: "JPY", Kind: underlying.KindStock,
		Status: underlying.StatusActive, Issuer: "edinet:E02144"},
}

type fakeUnderlyings struct{}

func (fakeUnderlyings) Current(context.Context) ([]underlying.Row, error) { return rows, nil }
func (fakeUnderlyings) History(context.Context, int) ([]underlying.Row, error) {
	return nil, nil
}

type fakeValuation struct{ state valuation.State }

func (f fakeValuation) Current(context.Context) (valuation.State, error) { return f.state, nil }
func (f fakeValuation) Reviews(context.Context, string) ([]valuation.Review, error) {
	return []valuation.Review{}, nil
}
func (f fakeValuation) RVersions(context.Context) ([]valuation.RVersion, error) {
	return []valuation.RVersion{}, nil
}

// state is a valuation of NVDA: V 178 on 11-10 gives fair 151, buy zone 106 to 113, fair zone
// 133 to 169, heavy 91 and trim 189.
func state(v string) valuation.State {
	return valuation.State{
		Entries: []valuation.Entry{{
			Profile: valuation.Profile{CompanyKey: "US:NVDA", Symbol: "NVDA", Currency: "USD", RMarket: "US"},
			Current: &valuation.Review{CompanyKey: "US:NVDA", VersionDate: "2026-11-10", Status: "effective", V: v, P: "3"},
		}},
		RVersion: &valuation.RVersion{RUS: "0.8483", RJP: "1", RHKCN: "1"},
		Margin: &valuation.MarginTableVersion{Rows: []valuation.MarginTableRow{
			{PFrom: "1", M: "0.25", W: "0.12", H: "0.40", S: "0.25"},
		}},
	}
}

type fakeFacts struct{ facts []contracts.FundamentalFact }

func (f fakeFacts) FactsWithPeriodFiledBy(context.Context, string, string, contracts.Day) ([]contracts.FundamentalFact, error) {
	return f.facts, nil
}

type fakeCalc struct{ quarters []companydataapi.Quarter }

func (f fakeCalc) Quarters([]contracts.FundamentalFact) ([]companydataapi.Quarter, error) {
	return f.quarters, nil
}
func (f fakeCalc) Summarize(companydataapi.SummaryInput) (companydataapi.Summary, error) {
	return companydataapi.Summary{}, nil
}

type fakeFilings contracts.Day

func (f fakeFilings) LatestQuarterFiled(_ context.Context, _ string, subjects []string, _ contracts.Day) (map[string]contracts.Day, error) {
	return map[string]contracts.Day{subjects[0]: contracts.Day(f)}, nil
}

type fakeEarnings struct{ report string }

func (f fakeEarnings) EarningsDates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.EarningsDate, error) {
	d, err := time.Parse(time.DateOnly, f.report)
	if err != nil {
		return nil, nil
	}
	r := types.SerializableDate{Time: d}
	return []contracts.EarningsDate{{Status: "listed", ReportDate: &r}}, nil
}

type fakeSeries struct{ day string }

func (f fakeSeries) SeriesPoints(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SeriesPoint, error) {
	d, err := time.Parse(time.DateOnly, f.day)
	if err != nil {
		return nil, err
	}
	v := 5.0
	return []contracts.SeriesPoint{{SeriesID: "DGS10", ObservationDate: types.SerializableDate{Time: d}, Value: &v}}, nil
}

// input is NVDA at the given close on 12-24, with a report filed 11-15 (not stale).
func input(t *testing.T, closeText string) company_page.Input {
	t.Helper()
	closeDay := sdate(t, "2026-12-24")
	calc := valuelines.New()
	bars := func(_ context.Context, symbol string, _, _ contracts.Day) ([]contracts.PriceBar, error) {
		if symbol != "NVDA" {
			return nil, nil
		}
		return []contracts.PriceBar{{SessionDay: closeDay, Close: closeText, Currency: "USD"}}, nil
	}
	return company_page.Input{
		Now: time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC), Today: today, Key: "US:NVDA",
		Underlyings: fakeUnderlyings{}, Valuation: fakeValuation{state("178")}, Bars: bars,
		Facts: fakeFacts{nvdaFacts(t)}, Filings: fakeFilings("2026-11-15"),
		Earnings: fakeEarnings{"2027-02-24"}, Series: fakeSeries{day: "2026-12-23"},
		Quarters: fakeCalc{nvdaQuarters(t)}, Lines: calc,
		Resolve: func(ctx context.Context, e valuation.Entry, st valuation.State, day contracts.Day) (*company_page.Resolved, error) {
			r, err := valuation_page.Resolve(ctx, e, st, closeReader{bars}, calc, day)
			if err != nil || r == nil {
				return nil, err
			}
			return &company_page.Resolved{Lines: r.Lines, Band: r.Band, Close: r.Close, CloseDay: r.CloseDay}, nil
		},
		Stale:  valuation_page.Stale,
		Health: companyhealth.Compute, Cash: cashvalue.Compute, CashParams: cashvalue.DefaultParams(),
		PE: pepb.New(gonumstats.New()),
	}
}

// doc is what the tests read of the page.
type doc struct {
	Schema  string `json:"schema"`
	Company *struct {
		Key string `json:"key"`
	} `json:"company"`
	Choices []struct{ Key, Label, Path string } `json:"choices"`
	Header  *struct {
		Title     string `json:"title"`
		PriceText string `json:"price_text"`
	} `json:"header"`
	Summary *struct {
		Tags     []struct{ Text string }             `json:"tags"`
		Sentence string                              `json:"sentence"`
		Cards    []struct{ Key, Value, Note string } `json:"cards"`
	} `json:"summary"`
	Health *struct {
		Sentence string `json:"sentence"`
		Reason   string `json:"reason"`
		Aspects  []struct {
			Name      string `json:"name"`
			CountText string `json:"count_text"`
			Items     []struct{ Key, State, Text string }
		} `json:"aspects"`
	} `json:"health"`
	Price *struct {
		Sentence string           `json:"sentence"`
		Reason   string           `json:"reason"`
		Chart    *json.RawMessage `json:"chart"`
		Footnote string           `json:"footnote"`
	} `json:"price"`
	Cash *struct {
		Sentence string                              `json:"sentence"`
		Reason   string                              `json:"reason"`
		Rows     []struct{ Key, Note, Value string } `json:"rows"`
	} `json:"cash"`
	Quarters *struct {
		Sentence string `json:"sentence"`
		Reason   string `json:"reason"`
		Bars     []struct {
			Label       string `json:"label"`
			RevenueText string `json:"revenue_text"`
			IncomeText  string `json:"income_text"`
		} `json:"bars"`
	} `json:"quarters"`
	Sources *struct {
		Lines []string `json:"lines"`
	} `json:"sources"`
	Gaps []struct{ Reason, Text string } `json:"gaps"`
}

func build(t *testing.T, in company_page.Input) doc {
	t.Helper()
	b, err := company_page.Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if d.Summary == nil && d.Company != nil {
		t.Fatalf("no summary: %s", b)
	}
	return d
}

func (d doc) sentence() string {
	if d.Summary == nil {
		return ""
	}
	return d.Summary.Sentence
}

func (d doc) tags() string {
	out := []string{}
	if d.Summary == nil {
		return ""
	}
	for _, tag := range d.Summary.Tags {
		out = append(out, tag.Text)
	}
	return strings.Join(out, ",")
}

type closeReader struct {
	bars func(context.Context, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error)
}

func (c closeReader) StockIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return []store.InstrumentName{{InstrumentID: 1, Name: "NVDA"}}, nil
}

func (c closeReader) PriceBars(ctx context.Context, _ int64, _ string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	return c.bars(ctx, "NVDA", from, to)
}
