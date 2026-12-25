package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/household_page"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

const (
	// todaySGOV is the short-term treasury fund that counts with the cash.
	todaySGOV = "SGOV"
	// todayComingDays is how far ahead events are read.
	todayComingDays = 45
)

// todayAccountOf is what there is to handle (the notices and the structures to decide, as the home page takes
// them) and the cash after assignment of the family page.
func todayAccountOf(a *app, rd siteReaders, day contracts.Day, now time.Time) func(context.Context) (today_page.Account, error) {
	return func(ctx context.Context) (today_page.Account, error) {
		var out today_page.Account
		items, err := todayItems(ctx, a, rd, homeClock{now}, string(day))
		if err != nil {
			return out, err
		}
		out.Items = items
		cash, err := todayCash(ctx, householdConfig(a, rd), day, now)
		out.Cash = cash
		return out, err
	}
}

type todayMoney struct {
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
}

// todayCash takes the cash after assignment from the family page, which leaves out the legs suspected closed,
// and the value of the SGOV held, counted the way that page counts a company.
func todayCash(ctx context.Context, cfg household_page.Config, day contracts.Day, now time.Time) (today_page.CashAfter, error) {
	var out today_page.CashAfter
	doc, err := household_page.BuildFamily(ctx, cfg, day, now)
	if err != nil {
		return out, fmt.Errorf("family page: %w", err)
	}
	var page struct {
		CashAfter struct {
			Rows []struct {
				Amount todayMoney `json:"amount"`
			} `json:"rows"`
			Totals      []todayMoney `json:"totals"`
			TotalLabels []string     `json:"total_labels"`
			Gap         *struct {
				Text string `json:"text"`
			} `json:"gap"`
		} `json:"cash_after"`
	}
	if err := decodePage(doc, &page); err != nil {
		return out, err
	}
	// the family page shows the figure in the total, or in the one row of a book of one account
	after := page.CashAfter
	var figure todayMoney
	switch {
	case len(after.Totals) > 0:
		figure, out.CashOnly = after.Totals[0], len(after.TotalLabels) > 0
	case len(after.Rows) == 1:
		figure = after.Rows[0].Amount
	}
	if total, err := figure.Value.Float64(); err == nil {
		out.Total, out.Text = total, figure.Text
	} else if after.Gap != nil {
		out.Reason = after.Gap.Text
	}
	held, err := household_page.CompanyExposure(ctx, cfg, []string{todaySGOV}, day)
	if err != nil {
		return out, fmt.Errorf("value of %s: %w", todaySGOV, err)
	}
	if v, err := held.Value.Value, held.Reason; err == "" {
		sgov, parseErr := json.Number(v).Float64()
		out.Sgov, out.NoSgov = sgov, parseErr != nil
	} else {
		out.NoSgov = true
	}
	return out, nil
}

// todayComing are the stored macro events and the reports of the held companies.
func todayComing(a *app, rd siteReaders, day contracts.Day,
	firms func(context.Context) (todayFirms, error)) func(context.Context) (today_page.Coming, error) {
	return func(ctx context.Context) (today_page.Coming, error) {
		var out today_page.Coming
		d, err := time.Parse(time.DateOnly, string(day))
		if err != nil {
			return out, fmt.Errorf("day %q: %w", day, err)
		}
		events, err := rd.macroEvents.Between(ctx, day, contracts.Day(d.AddDate(0, 0, todayComingDays).Format(time.DateOnly)))
		if err != nil {
			return out, fmt.Errorf("read events: %w", err)
		}
		for _, e := range events {
			out.Events = append(out.Events, today_page.Event{Day: e.Date, Kind: e.Kind})
		}
		// a failed read of the companies leaves the macro events: the block says what it lacks
		if firms == nil {
			out.NoReports = true
			return out, nil
		}
		got, err := firms(ctx)
		if err != nil {
			a.log.Warn("today page: report days not read", "component", "ot", "status", "failed", "err", causeText(err))
			out.NoReports = true
			return out, nil
		}
		out.HoldsJapan = got.japan
		for _, c := range got.companies {
			if c.Held && c.Earnings != "" {
				out.Events = append(out.Events, today_page.Event{Day: c.Earnings, Company: c.Name})
			}
		}
		return out, nil
	}
}
