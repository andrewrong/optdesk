package option_candidates_page

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// PutContract is one short put this page judges fit: Yield is the annualised yield as the page writes it and
// YieldPct the same as a number, Premium the money of one contract and Below the page's distance below spot.
type PutContract = struct {
	Strike, Premium        string
	Expiry, NextEarnings   contracts.Day
	Yield, YieldPct, Below string
}

// CompanyPutsResult is what this page says of the stored short puts of one company.
type CompanyPutsResult struct {
	Total       int    // the rows of the company the link lists
	Quote, Path string // the quote line of the page and the address of the company's own view
	Fits        []PutContract
}

// CompanyRows looks back for the data day of the currency ("" for US) as the page does and returns the rows read
// of that day. read says whether the day has a run at all, whether or not the company is in it.
func CompanyRows(ctx context.Context, day contracts.Day, currency string, at time.Time,
	read func(context.Context, contracts.Day) ([]store.Candidate, bool, error)) (contracts.Day, []store.Candidate, error) {
	build := buildDayOf(groupSpec{currency: currency}, day, at)
	for i := 0; i <= lookbackDays; i++ {
		d, err := daysBack(build, i)
		if err != nil {
			return "", nil, fmt.Errorf("option_candidates_page: bad day %q: %w", day, err)
		}
		rows, ran, err := read(ctx, d)
		if err != nil {
			return "", nil, fmt.Errorf("option_candidates_page: read the company's short puts: %w", err)
		}
		if ran {
			return d, rows, nil
		}
	}
	return "", nil, nil
}

// CompanyPuts judges the stored short puts of one company on the data day gd with the rule, the texts and the
// cached price of this page. A row of the wide-spread tier is one to check, not a fit.
func CompanyPuts(ctx context.Context, c Config, rows []store.Candidate, gd contracts.Day, currency string,
	at time.Time) (CompanyPutsResult, error) {
	if len(rows) == 0 {
		return CompanyPutsResult{}, nil
	}
	tickers, err := tickersOf(ctx, c.Names, rows)
	if err != nil {
		return CompanyPutsResult{}, err
	}
	rows = namedRows(rows, tickers)
	j, err := judgeGroup(ctx, c, groupRead{day: gd, rows: rows, cur: currency}, at)
	if err != nil || j == nil {
		return CompanyPutsResult{}, err
	}
	env := rowEnv{cur: currency, spots: spotsOf(ctx, c, rows)}
	out := CompanyPutsResult{}
	var fits []store.Candidate
	for i, r := range rows {
		v, ok := j.verdicts[tierKey(r, i)]
		if !ok {
			continue
		}
		if id, _ := tierIDOf(v); id != tierFitsID || hasWideLimitMark(r) {
			continue
		}
		p := PutContract{Strike: r.Strike, Premium: v.PerContract, Expiry: r.Expiry, YieldPct: v.YieldPct}
		if v.YieldPct != "" {
			p.Yield = percentOf(v.YieldPct)
		}
		if below := env.belowSpotPair(v, r); below.Gap == nil {
			p.Below = below.Main
		}
		if r.NextEarnings != nil && *r.NextEarnings >= gd {
			p.NextEarnings = *r.NextEarnings
		}
		out.Fits, fits = append(out.Fits, p), append(fits, r)
	}
	shown := rows[0].UnderlyingID
	if len(fits) > 0 {
		shown = fits[0].UnderlyingID
	}
	for _, r := range rows {
		if r.UnderlyingID == shown {
			out.Total++
		}
	}
	out.Path = allURLOf(strconv.Itoa(shown))
	out.Quote = companyQuoteOf(ctx, c, rows, gd, currency, at)
	return out, nil
}

// companyQuoteOf is the quote line of the company strips of the page, one text per share class that differs.
func companyQuoteOf(ctx context.Context, c Config, rows []store.Candidate, gd contracts.Day, currency string,
	at time.Time) string {
	var companies []companyView
	for _, r := range rows {
		if !slices.ContainsFunc(companies, func(v companyView) bool { return v.Key == companyKey(r) }) {
			companies = append(companies, companyView{Key: companyKey(r)})
		}
	}
	applyQuotes(ctx, c, companies, groupRead{day: gd, cur: currency, all: rows}, at)
	var texts []string
	for _, v := range companies {
		if !slices.Contains(texts, v.quote.text) {
			texts = append(texts, v.quote.text)
		}
	}
	return strings.Join(texts, zhQuoteBetween)
}
