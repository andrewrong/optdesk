package option_candidates_page

import (
	"context"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// spotRead is the answer of Config.CurrentPrice for one company: ok false is no cached price.
type spotRead struct {
	shared.CurrentPrice
	ok bool
}

const spotTimeLayout = "2006-01-02 15:04"

// spotsOf reads the cached price of every company of rows, keyed by the underlying id text. nil without a reader.
// A reader error is a company with no price, like a missing row.
func spotsOf(ctx context.Context, c Config, rows []store.Candidate) map[string]spotRead {
	if c.CurrentPrice == nil {
		return nil
	}
	out := map[string]spotRead{}
	for _, r := range rows {
		k := strconv.Itoa(r.UnderlyingID)
		if _, done := out[k]; done {
			continue
		}
		p, ok, err := c.CurrentPrice(ctx, r.Issuer)
		out[k] = spotRead{CurrentPrice: p, ok: ok && err == nil}
	}
	return out
}

// applyCached sets the price fields of the strip from the cached price: the price, its time and the stale mark, and
// the time the option quotes of the stored rows were taken. Without a cached price the strip says so.
func (v *companyView) applyCached(s spotRead, r store.Candidate, cur string, zone *time.Location) {
	q := r.ComputedAt.In(zone).Format(spotTimeLayout)
	v.QuoteAt = &q
	if !s.ok {
		return
	}
	m, ok := moneyText(s.Price, cur)
	if !ok {
		return
	}
	at := s.At.In(zone).Format(spotTimeLayout)
	v.Spot, v.SpotText, v.SpotAt, v.SpotStale = m, &m, &at, s.Stale
	v.SpotDay = at[:10]
	note := at
	v.SpotNote = &note
}

// belowSpotFrom is the distance of the break-even below the cached price, in percent: (price - break-even) / price.
// Empty when either is unreadable or there is no price.
func belowSpotFrom(s spotRead, breakEven string) string {
	if !s.ok {
		return ""
	}
	p, err1 := decimal.NewFromString(s.Price)
	b, err2 := decimal.NewFromString(breakEven)
	if err1 != nil || err2 != nil || !p.IsPositive() {
		return ""
	}
	return p.Sub(b).Div(p).Mul(decimal.NewFromInt(100)).StringFixed(4)
}
