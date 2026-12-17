package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/pages/option_boards"
)

// liveSpotWait bounds the one snapshot call that asks the prices of the underlyings.
const liveSpotWait = 10 * time.Second

// keepSpots asks the price of the underlying of each symbol of ask in the same broker session as the option rows
// and stores it with them. A symbol whose price did not come loses an older price, so a page never shows a new
// option row beside a price of an earlier pull.
func (l *liveQuotes) keepSpots(ctx context.Context, b broker.Broker, targets []optionopen.Target, ask []string) {
	var syms []string
	var cs []broker.Contract
	seen := map[string]bool{}
	for _, t := range targets {
		s := strings.ToUpper(t.Symbol)
		if seen[s] || !containsSym(ask, s) {
			continue
		}
		seen[s] = true
		syms, cs = append(syms, s), append(cs, t.Under)
	}
	if len(cs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, liveSpotWait)
	defer cancel()
	qs, err := b.Snapshot(ctx, broker.KindSnapshot, cs)
	at := l.d.Clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, s := range syms {
		e := l.cache[s]
		if e == nil {
			e = &liveEntry{rows: map[int]contracts.OptionOpen{}}
			l.cache[s] = e
		}
		e.spot, e.spotAt = "", time.Time{}
		if err != nil || i >= len(qs) {
			continue
		}
		if p, ok := quotePrice(qs[i]); ok {
			e.spot, e.spotAt = p, at
		}
	}
}

func containsSym(syms []string, s string) bool {
	return slices.Contains(syms, s)
}

// quotePrice is the last price of a quote, else the middle of bid and ask; false when there is neither.
func quotePrice(q broker.Quote) (string, bool) {
	if q.Status != broker.StatusOK && q.Status != broker.StatusPartial {
		return "", false
	}
	var v float64
	switch {
	case q.Last != nil && *q.Last > 0:
		v = *q.Last
	case q.Bid != nil && q.Ask != nil && *q.Bid > 0 && *q.Ask > 0:
		v = (*q.Bid + *q.Ask) / 2
	default:
		return "", false
	}
	return strconv.FormatFloat(v, 'f', -1, 64), true
}

const pullLayout = "2006-01-02 15:04:05"

// withPullTimes fills the pull times of the entries of syms into a and appends them to its notice (Chinese, full
// date and seconds): the option rows, the price, and the oldest time when older rows were reused.
func (l *liveQuotes) withPullTimes(a liveAnswer, syms []string) liveAnswer {
	l.mu.Lock()
	for _, s := range syms {
		e := l.cache[s]
		if e == nil || len(e.rows) == 0 {
			continue
		}
		if a.OptOldest.IsZero() || e.at.Before(a.OptOldest) {
			a.OptOldest = e.at
		}
		if e.at.After(a.OptNewest) {
			a.OptNewest = e.at
		}
	}
	var price string
	for _, s := range syms {
		if e := l.cache[s]; e != nil && e.spot != "" && (a.SpotAt.IsZero() || e.spotAt.Before(a.SpotAt)) {
			price, a.SpotAt = e.spot, e.spotAt
		}
	}
	l.mu.Unlock()
	if a.OptNewest.IsZero() {
		return a
	}
	zone := l.d.Zone
	if zone == nil {
		zone = time.UTC
	}
	a.Notice += option_boards.ZhNoticeJoin + l.pullText(a, price, zone)
	return a
}

func (l *liveQuotes) pullText(a liveAnswer, price string, zone *time.Location) string {
	tokyo := l.markets[len(l.markets)-1].zone
	full := func(t time.Time) string {
		return fmt.Sprintf(option_boards.ZhPullFull, t.In(zone).Format(pullLayout), t.In(tokyo).Format(time.TimeOnly))
	}
	text := fmt.Sprintf(option_boards.ZhLiveOpt, full(a.OptNewest))
	if a.OptOldest.Before(a.OptNewest) {
		text = fmt.Sprintf(option_boards.ZhLiveOptRange, full(a.OptNewest), full(a.OptOldest))
	}
	switch {
	case price == "":
		return text + option_boards.ZhNoticeJoin + option_boards.ZhSpotNone
	case a.SpotAt.Format(pullLayout) == a.OptNewest.Format(pullLayout):
		return text + option_boards.ZhClauseJoin + fmt.Sprintf(option_boards.ZhSpotSame, price)
	}
	return text + option_boards.ZhClauseJoin + fmt.Sprintf(option_boards.ZhSpotAt, price, full(a.SpotAt))
}
