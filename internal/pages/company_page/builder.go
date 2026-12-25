package company_page

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

const (
	schemaName = "company_page"
	runID      = "company"
	timeLayout = "2006-01-02T15:04:05-07:00"

	sourceSEC   = "sec"
	cikPrefix   = "cik:"
	edinet      = "edinet:"
	basisStart  = contracts.Day("1900-01-01")
	closeWindow = 30 // days back from the page day a close still counts, as the valuation page
)

// company is what was read of the chosen company; every block is written from it.
type company struct {
	in  Input
	row underlying.Row

	bars     []contracts.PriceBar
	close    string // "" when there is none within closeWindow
	closeDay contracts.Day

	facts    []contracts.FundamentalFact
	quarters []companydataapi.Quarter // newest first
	noData   string                   // why there are no quarters, "" when there are
	filed    contracts.Day            // newest 10-Q or 10-K

	review   *valuation.Review
	resolved *Resolved
	linesBad bool
	cash     cashvalueapi.Result

	classes []string // the symbols of the company's share classes, the chosen one first
	holding *Holding // nil without a reader
	puts    putRead

	gaps []gapVM
}

func (c *company) gap(reason, text string) {
	c.gaps = append(c.gaps, gapVM{Kind: "gap", Reason: reason, Text: text})
}

// Build returns the JSON of page.company_page.v1. A key that is empty or unknown gives the list of
// companies and one gap. A read that fails is a gap, never a 0; only a nil requirement is an error.
func Build(ctx context.Context, in Input) ([]byte, error) {
	if in.Underlyings == nil || in.Quarters == nil || in.Lines == nil || in.Resolve == nil || in.Stale == nil ||
		in.Health == nil || in.Cash == nil || in.PE == nil {
		return nil, errors.New("company_page: a reader or a calculator is nil")
	}
	vm := pageVM{Schema: schemaName, SchemaVersion: 1, RunID: runID, BuiltAt: in.Now.Format(timeLayout),
		Choices: []choiceVM{}, Gaps: []gapVM{}}
	rows, err := in.Underlyings.Current(ctx)
	if err != nil {
		vm.Gaps = append(vm.Gaps, gapVM{"gap", "read_failed", textListFailed})
		return json.Marshal(vm)
	}
	row, ok := find(rows, in.Key)
	if !ok {
		vm.Choices = choices(rows)
		vm.Gaps = append(vm.Gaps, gapVM{"gap", "unknown_company", textNoCompany})
		return json.Marshal(vm)
	}
	c := &company{in: in, row: row, gaps: []gapVM{}}
	c.classes = classesOf(rows, row)
	c.readHolding(ctx)
	c.readPuts(ctx)
	c.readBars(ctx)
	c.readStatements(ctx)
	c.readValuation(ctx)
	c.cash = in.Cash(cashvalueapi.Input{Quarters: c.quarters, Price: c.close, SIC: c.sic(), Params: in.CashParams})

	vm.Company = &companyVM{Key: row.Key, Symbol: row.Symbol, Name: row.Name, Currency: row.Currency}
	vm.Header = c.header()
	vm.Summary = c.summary()
	vm.Health = c.health(ctx)
	vm.Price = c.price()
	vm.Cash = c.cashBlock()
	vm.Quarters = c.quartersBlock()
	vm.Position = c.positionBlock()
	vm.Puts = c.putsBlock(ctx)
	vm.Sources = c.sources(ctx)
	vm.Gaps = c.gaps
	return json.Marshal(vm)
}

func (c *company) readBars(ctx context.Context) {
	if c.in.Bars == nil {
		return
	}
	bars, err := c.in.Bars(ctx, c.row.Symbol, basisStart, c.in.Today)
	if err != nil {
		c.gap("bars_read_failed", textBarsRead)
		return
	}
	c.bars = bars
	if len(bars) == 0 {
		return
	}
	last := bars[len(bars)-1]
	day := contracts.Day(last.SessionDay.Format(time.DateOnly))
	if day >= daysBefore(c.in.Today, closeWindow) {
		c.close, c.closeDay = last.Close, day
	}
}

// readStatements reads the facts, the quarters and the newest filing day of the company.
func (c *company) readStatements(ctx context.Context) {
	switch {
	case c.row.Market == "JP" || strings.HasPrefix(c.row.Issuer, edinet):
		c.noData = textJP
		return
	case !strings.HasPrefix(c.row.Issuer, cikPrefix):
		c.noData = textNoCIK
		return
	case c.in.Facts == nil:
		c.noData = textFactsRead
		return
	}
	facts, err := c.in.Facts.FactsWithPeriodFiledBy(ctx, sourceSEC, c.row.Issuer, c.in.Today)
	if err != nil {
		c.noData = textFactsRead
		return
	}
	c.facts = facts
	qs, err := c.in.Quarters.Quarters(facts)
	switch {
	case err != nil:
		c.noData = textFactsRead
	case len(qs) == 0:
		c.noData = textNoQuarters
	default:
		c.quarters = qs
	}
	if c.in.Filings != nil {
		days, err := c.in.Filings.LatestQuarterFiled(ctx, sourceSEC, []string{c.row.Issuer}, c.in.Today)
		if err != nil {
			c.gap("filings_unavailable", textFactsRead)
			return
		}
		c.filed = days[c.row.Issuer]
	}
}

// readValuation takes the company's own entry of the valuation state and resolves its lines.
func (c *company) readValuation(ctx context.Context) {
	if c.in.Valuation == nil {
		c.gap("valuation_unavailable", textValuationRead)
		return
	}
	st, err := c.in.Valuation.Current(ctx)
	if err != nil {
		c.gap("valuation_unavailable", textValuationRead)
		return
	}
	for _, e := range st.Entries {
		if e.Profile.CompanyKey != c.row.Key || e.Current == nil {
			continue
		}
		c.review = e.Current
		r, err := c.in.Resolve(ctx, e, st, c.in.Today)
		if err != nil || r == nil {
			c.linesBad = true
			return
		}
		c.resolved = r
	}
}

// stale reports whether the valuation is older than the newest report.
func (c *company) stale() bool {
	return c.review != nil && c.filed != "" && c.in.Stale(c.review.VersionDate, c.filed)
}

// sic is the newest stored industry code of the company, "" when there is none.
func (c *company) sic() string {
	var value string
	var filed time.Time
	for _, f := range c.facts {
		if f.Concept == "StandardIndustrialClassification" && (value == "" || f.Filed.After(filed)) {
			value, filed = f.Value, f.Filed.Time
		}
	}
	return value
}

func find(rows []underlying.Row, key string) (underlying.Row, bool) {
	for _, r := range rows {
		if key != "" && r.Key == key && listed(r) {
			return r, true
		}
	}
	return underlying.Row{}, false
}

func listed(r underlying.Row) bool {
	return r.Kind == underlying.KindStock && r.Status != underlying.StatusRetired
}

func choices(rows []underlying.Row) []choiceVM {
	out := []choiceVM{}
	for _, r := range rows {
		if listed(r) {
			out = append(out, choiceVM{Key: r.Key, Label: title(r), Path: "/company?c=" + url.QueryEscape(r.Key)})
		}
	}
	return out
}

func title(r underlying.Row) string {
	if r.Name == "" || r.Name == r.Symbol {
		return r.Symbol
	}
	return r.Name + " " + r.Symbol
}
