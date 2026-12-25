package company_page

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// reportLookback is how far back an announced report date is looked for.
const reportLookback = 30

// nextReport is the report date of the newest answer that lists one from the page day on.
func (c *company) nextReport(ctx context.Context) contracts.Day {
	if c.in.Earnings == nil || c.row.Issuer == "" {
		return ""
	}
	rows, err := c.in.Earnings.EarningsDates(ctx, c.row.Issuer, daysBefore(c.in.Today, reportLookback), c.in.Today)
	if err != nil {
		return ""
	}
	var next contracts.Day
	for _, r := range rows { // ascending by day, the later answer wins
		if r.ReportDate == nil {
			continue
		}
		if d := contracts.Day(r.ReportDate.Format(time.DateOnly)); d >= c.in.Today {
			next = d
		}
	}
	return next
}

func (c *company) sources(ctx context.Context) *sourcesVM {
	out := &sourcesVM{Title: titleSources, Lines: []string{}}
	add := func(format string, a ...any) { out.Lines = append(out.Lines, fmt.Sprintf(format, a...)) }
	if next := c.nextReport(ctx); next != "" {
		add(fmtSourceReport, c.date(next))
	} else {
		add(textSourceNoReport)
	}
	if c.close != "" {
		add(fmtSourceClose, c.date(c.closeDay))
	}
	if c.filed != "" {
		add(fmtSourceFiling, c.date(c.filed))
	}
	if len(c.quarters) > 0 {
		add(textSourceFacts)
		out.Link = &linkVM{Label: textAllQuarters, Path: "/company-quarters?c=" + url.QueryEscape(c.row.Key)}
	}
	if c.review != nil {
		add(fmtSourceValuation, c.date(c.review.VersionDate))
	}
	if yield, day := c.treasury(ctx); yield != "" {
		add(fmtSourceTreasury, c.date(day), percentText(yield))
	}
	return out
}
