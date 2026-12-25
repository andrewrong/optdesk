package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/companydata"
	"github.com/andrewrong/optdesk/internal/compute/valuelines"
	"github.com/andrewrong/optdesk/internal/compute/valuelinesapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
	"github.com/andrewrong/optdesk/internal/pages/valuation_page"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

const (
	// todayCloseDays is how old a close may be to count, as the company page.
	todayCloseDays = 30
	// todayReportDays is how far back the answers about report dates are read.
	todayReportDays = 120
	// todaySource is the source of the filed facts, todayCIK the prefix of the issuers it has.
	todaySource = "sec"
	todayCIK    = "cik:"
)

// todayFirms are the followed companies, one per issuer, and whether a held name trades in yen.
type todayFirms struct {
	companies []today_page.Company
	japan     bool
}

// firmReads is what the companies of one build share.
type firmReads struct {
	rd    siteReaders
	day   contracts.Day
	d     time.Time
	ids   map[string]int64
	state valuation.State
	filed map[string]contracts.Day
	held  map[string]bool
	calc  valuelinesapi.Calculator
}

// followed are the listed stocks, one row per issuer.
func followed(rows []underlying.Row) []underlying.Row {
	seen := map[string]bool{}
	var out []underlying.Row
	for _, r := range rows {
		if r.Kind != underlying.KindStock || r.Status == underlying.StatusRetired || (r.Issuer != "" && seen[r.Issuer]) {
			continue
		}
		seen[r.Issuer] = true
		out = append(out, r)
	}
	return out
}

// heldIssuer reports whether a share class of the issuer of r is held.
func heldIssuer(rows []underlying.Row, r underlying.Row, held map[string]bool) bool {
	return slices.ContainsFunc(rows, func(o underlying.Row) bool {
		return held[o.Symbol] && (o.Symbol == r.Symbol || (r.Issuer != "" && o.Issuer == r.Issuer))
	})
}

func readTodayFirms(ctx context.Context, rd siteReaders, day contracts.Day, now time.Time) (todayFirms, error) {
	var out todayFirms
	d, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return out, fmt.Errorf("day %q: %w", day, err)
	}
	rows, err := rd.underlying.Current(ctx)
	if err != nil {
		return out, fmt.Errorf("read underlyings: %w", err)
	}
	f := &firmReads{rd: rd, day: day, d: d, ids: map[string]int64{}, calc: valuelines.New()}
	if f.held, err = heldSymbols(ctx, rd, now); err != nil {
		return out, fmt.Errorf("read holdings: %w", err)
	}
	firms := followed(rows)
	if err := f.load(ctx, firms); err != nil {
		return out, err
	}
	for _, r := range firms {
		c := today_page.Company{Key: r.Key, Name: r.Name, Currency: r.Currency, Held: heldIssuer(rows, r, f.held)}
		if c.Name == "" {
			c.Name = r.Symbol
		}
		out.japan = out.japan || (c.Held && r.Currency == instrumentclass.CurrencyJPY)
		if err := f.fill(ctx, r, &c); err != nil {
			return out, err
		}
		out.companies = append(out.companies, c)
	}
	return out, nil
}

// load reads what is asked once for every company: instrument ids, the valuations and the newest filing days.
func (f *firmReads) load(ctx context.Context, firms []underlying.Row) error {
	var symbols, issuers []string
	for _, r := range firms {
		symbols = append(symbols, r.Symbol)
		if strings.HasPrefix(r.Issuer, todayCIK) {
			issuers = append(issuers, r.Issuer)
		}
	}
	if ids := todayStockIDs(f.rd); ids != nil && len(symbols) > 0 {
		names, err := ids.StockIDs(ctx, symbols)
		if err != nil {
			return fmt.Errorf("read stock ids: %w", err)
		}
		for _, n := range names {
			f.ids[n.Name] = n.InstrumentID
		}
	}
	if r := valuationReaderOf(f.rd); r != nil {
		st, err := r.Current(ctx)
		if err != nil {
			return fmt.Errorf("read valuations: %w", err)
		}
		f.state = st
	}
	if r := valuationFilingsOf(f.rd); r != nil && len(issuers) > 0 {
		filed, err := r.LatestQuarterFiled(ctx, todaySource, issuers, f.day)
		if err != nil {
			return fmt.Errorf("read filing days: %w", err)
		}
		f.filed = filed
	}
	return nil
}

func (f *firmReads) daysBefore(n int) contracts.Day {
	return contracts.Day(f.d.AddDate(0, 0, -n).Format(time.DateOnly))
}

// fill reads the close, the next report day and the valuation of one company.
func (f *firmReads) fill(ctx context.Context, r underlying.Row, c *today_page.Company) error {
	if err := f.fillClose(ctx, r, c); err != nil {
		return err
	}
	if f.rd.earnings != nil && r.Issuer != "" {
		rows, err := f.rd.earnings.EarningsDates(ctx, r.Issuer, f.daysBefore(todayReportDays), f.day)
		if err != nil {
			return fmt.Errorf("read report dates: %w", err)
		}
		for _, row := range rows { // ascending by day, the later answer wins
			if row.ReportDate == nil {
				continue
			}
			if next := contracts.Day(row.ReportDate.Format(time.DateOnly)); next >= f.day {
				c.Earnings = next
			}
		}
	}
	return f.fillValuation(ctx, r, c)
}

func (f *firmReads) fillClose(ctx context.Context, r underlying.Row, c *today_page.Company) error {
	id := f.ids[r.Symbol]
	if id == 0 || f.rd.bars == nil {
		return nil
	}
	bars, err := f.rd.bars.PriceBars(ctx, id, "trades", f.daysBefore(todayCloseDays), f.day)
	if err != nil {
		return fmt.Errorf("read bars of %s: %w", r.Symbol, err)
	}
	n := len(bars)
	if n == 0 {
		return nil
	}
	last, err := strconv.ParseFloat(bars[n-1].Close, 64)
	if err != nil {
		return nil //nolint:nilerr // a close that is no number is no close
	}
	c.Close, c.CloseDay = last, contracts.Day(bars[n-1].SessionDay.Format(time.DateOnly))
	if n > todayMove {
		if before, err := strconv.ParseFloat(bars[n-1-todayMove].Close, 64); err == nil && before != 0 {
			change := (last/before - 1) * 100
			c.FiveDay = &change
		}
	}
	return nil
}

func (f *firmReads) fillValuation(ctx context.Context, r underlying.Row, c *today_page.Company) error {
	for _, e := range f.state.Entries {
		if e.Profile.CompanyKey != r.Key || e.Current == nil {
			continue
		}
		c.Valued = e.Current.VersionDate
		if filed := f.filed[r.Issuer]; filed != "" && valuation_page.Stale(e.Current.VersionDate, filed) {
			c.Stale, c.Report = true, filed
			c.RevenueYoY = f.revenueYoY(ctx, r.Issuer)
		}
		got, err := valuation_page.Resolve(ctx, e, f.state, valuationClosesOf(f.rd), f.calc, f.day)
		if err != nil {
			return fmt.Errorf("price lines of %s: %w", r.Key, err)
		}
		if got != nil {
			c.Lines = todayLines(got.Lines)
		}
	}
	return nil
}

// todayLines are the four lines the page compares with; nil when one is no number.
func todayLines(l valuelinesapi.Lines) *today_page.Lines {
	var v [4]float64
	for i, text := range []string{l.BuyHigh, l.FairLow, l.FairHigh, l.Trim} {
		x, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil
		}
		v[i] = x
	}
	return &today_page.Lines{BuyHigh: v[0], FairLow: v[1], FairHigh: v[2], Trim: v[3]}
}

// revenueYoY is the revenue of the newest quarter against the same quarter a year before, in percent; nil when
// the facts do not give it. It only adds words to a row, so a failed read leaves them out.
func (f *firmReads) revenueYoY(ctx context.Context, issuer string) *float64 {
	facts := companyFacts(f.rd)
	if facts == nil {
		return nil
	}
	got, err := facts.FactsWithPeriodFiledBy(ctx, todaySource, issuer, f.day)
	if err != nil {
		return nil
	}
	quarters, err := companydata.Calc{}.Quarters(got)
	if err != nil || len(quarters) == 0 {
		return nil
	}
	newest := quarters[0]
	for _, q := range quarters[1:] {
		if q.Number != newest.Number || q.FiscalYear != newest.FiscalYear-1 {
			continue
		}
		now, errNow := strconv.ParseFloat(newest.Revenue.Value, 64)
		before, errBefore := strconv.ParseFloat(q.Revenue.Value, 64)
		if errNow != nil || errBefore != nil || before <= 0 {
			return nil
		}
		change := (now/before - 1) * 100
		return &change
	}
	return nil
}
