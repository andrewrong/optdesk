package option_candidates_page

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store"
)

// quoteFacts say where the option quotes of a company's stored candidates came from and when: the open scan of
// the rows day, or the close of the trading day before it.
type quoteFacts struct {
	at          *string // the time of the scan, in the page zone; nil from the close
	short, text string
	eod         bool
}

// exchangeOf is the zone of the market of the currency and the name of its city.
func exchangeOf(cur string) (zone, city string) {
	if cur == currencyJPY {
		return jpZone, zhQuoteTokyo
	}
	return "America/New_York", zhQuoteNewYork
}

// applyQuotes sets the quote source and time of every company from its stored rows (all of them, hidden ones too)
// and the stored open rows of the rows day; at is the build time.
func applyQuotes(ctx context.Context, c Config, companies []companyView, gr groupRead, at time.Time) {
	var open map[int][]time.Time // the scan times of each instrument of the rows day
	if c.OpenRows != nil {
		if rows, err := c.OpenRows.OptionOpen(ctx, gr.day); err == nil {
			open = map[int][]time.Time{}
			for _, r := range rows {
				open[r.InstrumentID] = append(open[r.InstrumentID], r.ReceivedAt)
			}
		}
	}
	for i := range companies {
		var own []store.Candidate
		for _, r := range gr.all {
			if strconv.Itoa(r.UnderlyingID) == companies[i].Key {
				own = append(own, r)
			}
		}
		if slices.ContainsFunc(own, fromClose) {
			companies[i].quote = closeQuoteOf(ctx, c, gr)
		} else {
			companies[i].quote = scanQuoteOf(c.Zone, gr.cur, own, open, at)
		}
		companies[i].QuoteAt = companies[i].quote.at
	}
}

// scanQuoteOf is the latest scan of the company's contracts not after the candidates were computed. It is called
// today's only when its date in the page zone is that of the build time at; otherwise its date is written.
func scanQuoteOf(zone *time.Location, cur string, own []store.Candidate, open map[int][]time.Time, at time.Time) quoteFacts {
	computed, scanned := latestComputed(own), time.Time{}
	for _, r := range own {
		for _, t := range open[r.InstrumentID] {
			if !t.After(computed) && t.After(scanned) {
				scanned = t
			}
		}
	}
	if scanned.IsZero() {
		return quoteFacts{short: zhQuoteUnknown, text: zhQuoteUnknown}
	}
	local := scanned.In(zone)
	full, clockText := local.Format(spotTimeLayout), local.Format(clockLayout)
	head, short := zhQuoteTodayScan, zhQuoteToday
	if day := local.Format(dayLayout); day != at.In(zone).Format(dayLayout) {
		head, short = monthDay(day)+zhQuoteScan, monthDay(day)
	}
	q := quoteFacts{at: &full, short: short + " " + clockText, text: head + " " + clockText}
	name, city := exchangeOf(cur)
	if loc, err := time.LoadLocation(name); err == nil {
		q.text += zhQuoteOpenParen + city + " " + scanned.In(loc).Format(clockLayout) + zhQuoteCloseParen
	}
	return q
}

const (
	clockLayout    = "15:04"
	summaryLayout  = "01-02 15:04"
	monthDayLayout = "01-02"
)

// fromClose reports whether the row was computed from the last close (the mark eod_fallback).
func fromClose(r store.Candidate) bool {
	marks, err := parseMarks(r.Marks)
	return err == nil && slices.Contains(marks, markEodFallback)
}

// closeQuoteOf is the close of the trading day before the rows day in the market's calendar; without a calendar
// that tells it, the date is left out.
func closeQuoteOf(ctx context.Context, c Config, gr groupRead) quoteFacts {
	q := quoteFacts{eod: true, short: zhQuoteLastClose, text: zhQuoteClose}
	if d, ok := sessionBefore(ctx, c, gr.cur, gr.day); ok {
		q.short += " " + monthDay(string(d))
		q.text += " " + monthDay(string(d))
	}
	return q
}

// sessionBefore is the latest trading day of the market before day.
func sessionBefore(ctx context.Context, c Config, cur string, day contracts.Day) (contracts.Day, bool) {
	if c.Calendar == nil {
		return "", false
	}
	id := instrumentclass.CalendarUS
	if cur == currencyJPY {
		id = instrumentclass.CalendarJP
	}
	d := day
	for range expectedScans {
		var err error
		if d, err = daysBack(d, 1); err != nil {
			return "", false
		}
		sess, err := c.Calendar.Session(ctx, id, d)
		if err != nil {
			return "", false
		}
		if sess.IsSession {
			return d, true
		}
	}
	return "", false
}

// setQuoteSummary writes the latest computing time of the group's rows and the number of companies of v by quote
// source; the yen sentence names its market. A nil v or rows without a computing time give none. The scans are
// today's only when the rows day is the date of the build time at in the page zone, and the close is yesterday's
// only when it is of the date before that.
func (v *overviewView) setQuoteSummary(ctx context.Context, c Config, gr groupRead, at time.Time) {
	if v == nil {
		return
	}
	computed := latestComputed(gr.all)
	if computed.IsZero() {
		return
	}
	eod, unknown := 0, 0
	for _, co := range v.Companies {
		switch {
		case co.QuoteEOD:
			eod++
		case co.QuoteAt == nil:
			unknown++
		}
	}
	head := zhQuoteComputed
	if gr.cur == currencyJPY {
		head = zhQuoteJapan + head
	}
	today := contracts.Day(at.In(c.Zone).Format(dayLayout))
	byScan, byClose := zhQuoteByScan, zhQuoteByClose
	if gr.day == today {
		byScan = zhQuoteByTodayScan
	}
	closed, ok := sessionBefore(ctx, c, gr.cur, gr.day)
	if yesterday, err := daysBack(today, 1); ok && err == nil && closed == yesterday {
		byClose = zhQuoteByLastClose
	}
	v.Texts.QuoteSummary = head + computed.In(c.Zone).Format(summaryLayout) +
		byScan + strconv.Itoa(len(v.Companies)-eod-unknown) + byClose + strconv.Itoa(eod) + zhQuoteCompanies
	if unknown > 0 {
		v.Texts.QuoteSummary += zhQuoteByUnknown + strconv.Itoa(unknown) + zhQuoteCompanies
	}
}

// latestComputed is the latest computing time of rows, the zero time without any.
func latestComputed(rows []store.Candidate) time.Time {
	var out time.Time
	for _, r := range rows {
		if r.ComputedAt.After(out) {
			out = r.ComputedAt
		}
	}
	return out
}
