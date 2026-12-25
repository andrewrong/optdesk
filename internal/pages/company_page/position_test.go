package company_page_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/pagefig"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/company_page"
	"github.com/andrewrong/optdesk/internal/pages/household_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// book is a family of two accounts on 12-24: what each holds and which short puts each ledger has.
type book struct {
	store.AccountReader
	currency string // of the account values
	empty    bool
	stocks   map[string][]store.Position
	puts     map[string][]compute.LedgerPosition
}

func (b book) Values(_ context.Context, alias, day string) ([]store.AccountValue, error) {
	net := map[string]string{"main": "150000.00", "wife": "50000.00"}[alias]
	if b.empty || day != string(today) {
		return nil, nil
	}
	at := time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)
	return []store.AccountValue{
		{Alias: alias, SessionDay: day, Tag: "NetLiquidation", Value: net, Currency: b.currency, CapturedAt: at},
		{Alias: alias, SessionDay: day, Tag: "TotalCashValue", Value: "1000.00", Currency: b.currency, CapturedAt: at},
	}, nil
}

func (b book) Positions(_ context.Context, alias, _ string) ([]store.Position, error) {
	return b.stocks[alias], nil
}

// Marks prices every stock of the alias at 140 (GOOG and GOOGL, conid 2 and 3, at 100).
func (b book) Marks(_ context.Context, alias, day string) ([]mark.PositionMark, error) {
	out := []mark.PositionMark{}
	for _, p := range b.stocks[alias] {
		price := "140"
		if p.ConID > 1 {
			price = "100"
		}
		out = append(out, mark.PositionMark{Alias: alias, SessionDay: day, ConID: p.ConID, Price: price, Currency: "USD", Basis: "close"})
	}
	return out, nil
}

func (b book) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) { return nil, nil }

func (b book) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{}, false, nil
}

func (b book) StoredAliases(context.Context) ([]string, error) { return nil, nil }

func (b book) Replay(in compute.LedgerInput, _ compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{Positions: b.puts[in.Alias]}
}

func (b book) SessionDays(_ context.Context, _ string, _, to contracts.Day) ([]contracts.SessionDay, error) {
	d, err := time.Parse(time.DateOnly, string(to))
	if err != nil {
		return nil, err
	}
	s := contracts.SessionDay{CalendarID: "XNYS", IsSession: true}
	s.SessionDay.Time = d
	return []contracts.SessionDay{s}, nil
}

func stock(symbol string, conID int64, quantity string) store.Position {
	return store.Position{ConID: conID, Symbol: symbol, SecType: "stock", Currency: "USD", Quantity: quantity}
}

func shortPut(symbol, strike, qty string) compute.LedgerPosition {
	return compute.LedgerPosition{Underlying: symbol, Status: "open", Right: "P", Quantity: qty, Strike: strike,
		Multiplier: "100", Currency: "USD", Expiry: "2027-01-29"}
}

// nvdaBook holds 100 NVDA (14000, 7% of 200000) in main and one NVDA 100 put (10000, to 12%) in wife.
func nvdaBook() book {
	return book{currency: "USD",
		stocks: map[string][]store.Position{"main": {stock("NVDA", 1, "100")}},
		puts:   map[string][]compute.LedgerPosition{"wife": {shortPut("NVDA", "100", "-1")}},
	}
}

// holdingsOf is the Holdings of the input, built as cmd/ot builds it: the family page's own reading of b.
func holdingsOf(cfg household_page.Config) func(context.Context, []string, contracts.Day) (company_page.Holding, error) {
	return func(ctx context.Context, symbols []string, day contracts.Day) (company_page.Holding, error) {
		e, err := household_page.CompanyExposure(ctx, cfg, symbols, day)
		return company_page.Holding(e), err
	}
}

func familyOf(b book) household_page.Config {
	return household_page.Config{
		Zone: time.UTC, Aliases: []string{"main", "wife"}, Account: b, Ledger: b, Sessions: b,
		Ledgers: func() compute.OptionLedger { return b }, Figures: pagefig.New, Family: pagefig.NewFamily,
		FamilyRisk: pagefig.NewFamilyRisk, Holdings: pagefig.NewHoldings, Marks: b,
	}
}

type positionDoc struct {
	Position *struct {
		Sentence string   `json:"sentence"`
		Reason   string   `json:"reason"`
		Footnote string   `json:"footnote"`
		Notes    []string `json:"notes"`
		Bars     []struct{ Key, Label, Text, Stock, Added string }
	} `json:"position"`
	Summary *struct {
		Cards []struct{ Key, Value, Note string }
	} `json:"summary"`
	Price  *struct{ Sentence string } `json:"price"`
	Health *struct{ Sentence string } `json:"health"`
}

func buildPosition(t *testing.T, in company_page.Input) positionDoc {
	t.Helper()
	b, err := company_page.Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d positionDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if d.Position == nil {
		t.Fatalf("no position block: %s", b)
	}
	return d
}

func (d positionDoc) shares() string {
	out := []string{}
	for _, b := range d.Position.Bars {
		out = append(out, b.Key+"="+b.Text)
	}
	return strings.Join(out, ",")
}

func (d positionDoc) card() string {
	for _, c := range d.Summary.Cards {
		if c.Key == "position" {
			return c.Value + " | " + c.Note
		}
	}
	return ""
}

func TestCompanyPositionShares(t *testing.T) {
	// covers: A1
	t.Parallel()
	in := input(t, "141.83")
	in.Holdings = holdingsOf(familyOf(nvdaBook()))
	d := buildPosition(t, in)
	if got := d.shares(); got != "now=7%,assigned=12%" {
		t.Fatalf("shares %q (%s)", got, d.Position.Reason)
	}
	if want := "现在占净值 7%。已卖的 1 份 100 put 如果被指派，会升到 12%。"; d.Position.Sentence != want {
		t.Errorf("sentence %q", d.Position.Sentence)
	}
	bars := d.Position.Bars
	if bars[0].Stock != "35.00" || bars[0].Added != "" || bars[1].Stock != "35.00" || bars[1].Added != "25.00" {
		t.Errorf("widths %+v", bars)
	}
	if !strings.HasPrefix(d.Position.Footnote, "条的最右端是 20%。") {
		t.Errorf("footnote %q", d.Position.Footnote)
	}
	if got := d.card(); got != "$14,000 | 100 股，占净值 7%" {
		t.Errorf("card %q", got)
	}
}

type underlyingsOf []underlying.Row

func (u underlyingsOf) Current(context.Context) ([]underlying.Row, error)      { return u, nil }
func (u underlyingsOf) History(context.Context, int) ([]underlying.Row, error) { return nil, nil }

func TestCompanyPositionMergesShareClasses(t *testing.T) {
	// covers: A2
	t.Parallel()
	row := func(symbol string) underlying.Row {
		return underlying.Row{Key: "US:" + symbol, Symbol: symbol, Name: "谷歌", Market: "US", Currency: "USD",
			Kind: underlying.KindStock, Status: underlying.StatusActive, Issuer: "cik:0001652044"}
	}
	b := book{currency: "USD",
		stocks: map[string][]store.Position{"main": {stock("GOOGL", 2, "100")}, "wife": {stock("GOOG", 3, "50")}},
		puts:   map[string][]compute.LedgerPosition{"wife": {shortPut("GOOG", "50", "-1")}},
	}
	in := input(t, "100")
	in.Key, in.Underlyings = "US:GOOGL", underlyingsOf{row("GOOGL"), row("GOOG"), rows[0]}
	in.Holdings = holdingsOf(familyOf(b))
	d := buildPosition(t, in)
	if got := d.shares(); got != "now=7.5%,assigned=10%" {
		t.Fatalf("shares %q (%s)", got, d.Position.Reason)
	}
	if got := d.card(); got != "$15,000 | 150 股，占净值 7.5%" {
		t.Errorf("card %q", got)
	}
}

func TestCompanyPositionSkipsClosedLegs(t *testing.T) {
	// covers: A3
	t.Parallel()
	cfg := familyOf(nvdaBook())
	cfg.StillHeld = func(_ context.Context, _ string, _ contracts.Day, ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		if len(ps) == 0 {
			return ps, nil
		}
		return nil, []string{"NVDA P100 2027-01-29 (-1)"}
	}
	in := input(t, "141.83")
	in.Holdings = holdingsOf(cfg)
	d := buildPosition(t, in)
	if got := d.shares(); got != "now=7%,assigned=7%" {
		t.Fatalf("shares %q (%s)", got, d.Position.Reason)
	}
	if !slices.ContainsFunc(d.Position.Notes, func(n string) bool { return strings.Contains(n, "NVDA P100 2027-01-29") }) {
		t.Errorf("the closed leg is not named: %v", d.Position.Notes)
	}
}

func TestCompanyPositionGaps(t *testing.T) {
	// covers: A7
	t.Parallel()
	noAccount, noRate := nvdaBook(), nvdaBook()
	noAccount.empty, noRate.currency = true, "JPY"
	for name, tc := range map[string]struct {
		holdings func(context.Context, []string, contracts.Day) (company_page.Holding, error)
		reason   string
	}{
		"no reader":  {nil, "账户"},
		"no account": {holdingsOf(familyOf(noAccount)), "没有账户数据"},
		"no rate":    {holdingsOf(familyOf(noRate)), "汇率"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(t, "141.83")
			in.Holdings = tc.holdings
			d := buildPosition(t, in)
			if !strings.Contains(d.Position.Reason, tc.reason) || len(d.Position.Bars) != 0 {
				t.Errorf("reason %q bars %v", d.Position.Reason, d.Position.Bars)
			}
			if d.Price == nil || d.Price.Sentence == "" || d.Health == nil || d.Health.Sentence == "" {
				t.Errorf("other blocks are gone: %+v", d)
			}
		})
	}
}
