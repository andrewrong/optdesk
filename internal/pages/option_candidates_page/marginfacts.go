package option_candidates_page

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store"
)

const netLiquidationTag = "NetLiquidation"

// marginsOf gives, for each alias of c.Aliases whose margin source is real or estimate, its net liquidation
// value and its current maintenance margin: the usage ratio of the notices rule (Notices.Evaluate, the same as
// option_notices_page) times the net liquidation value. An alias with no net liquidation value is left out and
// stays on the cash rule; an alias the rule gives no usage for is passed with no maintenance margin, which
// the tier rule judges as unknown. No Notices, Account or MarginSources gives none.
func marginsOf(ctx context.Context, c Config, gd contracts.Day) ([]optiontierapi.AccountMargin, error) {
	if c.Notices == nil || c.Account == nil || len(c.MarginSources) == 0 {
		return nil, nil
	}
	var out []optiontierapi.AccountMargin
	for _, alias := range c.Aliases {
		src := c.MarginSources[alias]
		if src != optiontierapi.SourceReal && src != optiontierapi.SourceEstimate {
			continue
		}
		m, ok, err := marginOf(ctx, c, alias, src, gd)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// marginOf reads the newest day with a net liquidation value among the group day and the cashAgeDays days before.
func marginOf(ctx context.Context, c Config, alias, src string, gd contracts.Day) (optiontierapi.AccountMargin, bool, error) {
	for age := 0; age <= cashAgeDays; age++ {
		day, err := daysBack(gd, age)
		if err != nil {
			return optiontierapi.AccountMargin{}, false, fmt.Errorf("option_candidates_page: bad day %q: %w", gd, err)
		}
		vals, err := c.Account.Values(ctx, alias, string(day))
		if err != nil {
			return optiontierapi.AccountMargin{}, false, fmt.Errorf("option_candidates_page: read account values of %s: %w", alias, err)
		}
		nlv, ok := netLiquidation(vals)
		if !ok {
			continue
		}
		pos, err := c.Account.Positions(ctx, alias, string(day))
		if err != nil {
			return optiontierapi.AccountMargin{}, false, fmt.Errorf("option_candidates_page: read account positions of %s: %w", alias, err)
		}
		in := compute.NoticeInput{Day: gd, Alias: alias, CaptureDay: day, Positions: noticePositions(pos),
			Values: noticeValues(vals), Source: src}
		in.Closes = noticeCloses(ctx, c, pos, gd)
		if src == optiontierapi.SourceEstimate {
			c.addMarkPrices(ctx, &in, alias, day, pos)
		}
		m := optiontierapi.AccountMargin{Alias: alias, Source: src, NLV: nlv.Value}
		res := c.Notices.Evaluate(in, c.NoticeParams)
		if res.Margin == nil {
			return m, true, nil
		}
		cur, err := decimal.NewFromString(res.Margin.Current)
		if err != nil {
			return m, true, nil
		}
		n, _ := decimal.NewFromString(nlv.Value)
		m.Maint, m.Partial = cur.Mul(n).String(), res.Margin.Partial
		return m, true, nil
	}
	return optiontierapi.AccountMargin{}, false, nil
}

// netLiquidation is the first stored NetLiquidation row with a value.
func netLiquidation(vals []store.AccountValue) (store.AccountValue, bool) {
	for _, v := range vals {
		if v.Tag == netLiquidationTag && v.Value != "" {
			return v, true
		}
	}
	return store.AccountValue{}, false
}

// noticeCloses reads the closes of the symbols of pos; a failed or missing reader gives none, so the rule
// lists the symbols as missing and the figure is partial.
func noticeCloses(ctx context.Context, c Config, pos []store.Position, day contracts.Day) []compute.NoticeClose {
	if c.Closes == nil {
		return nil
	}
	seen := map[string]bool{}
	var symbols []string
	for _, p := range pos {
		if p.Symbol != "" && !seen[p.Symbol] {
			seen[p.Symbol] = true
			symbols = append(symbols, p.Symbol)
		}
	}
	closes, err := c.Closes(ctx, symbols, day)
	if err != nil {
		return nil
	}
	return closes
}

// addMarkPrices sets the mark price of each option position of the estimate from the stored mark of its conid;
// a failed or missing mark read leaves the options without one.
func (c Config) addMarkPrices(ctx context.Context, in *compute.NoticeInput, alias string, day contracts.Day, pos []store.Position) {
	if c.Marks == nil {
		return
	}
	marks, err := c.Marks.Marks(ctx, alias, string(day))
	if err != nil {
		return
	}
	price := map[int64]string{}
	for _, m := range marks {
		if m.Price != "" && m.Status == "ok" {
			price[m.ConID] = m.Price
		}
	}
	for i, p := range pos {
		if i < len(in.Positions) {
			in.Positions[i].MarkPrice = price[p.ConID]
		}
	}
}

// noticePositions converts the stored positions to the plain values of the notices rule; the stored sec type
// words stock and option become the broker words.
func noticePositions(rows []store.Position) []compute.NoticePosition {
	out := make([]compute.NoticePosition, 0, len(rows))
	for _, p := range rows {
		out = append(out, compute.NoticePosition{Symbol: p.Symbol, SecType: ruleSecType(p.SecType), Expiry: p.Expiry,
			Strike: p.Strike, Right: p.Right, Multiplier: p.Multiplier, Quantity: p.Quantity, Currency: p.Currency})
	}
	return out
}

func ruleSecType(stored string) string {
	switch stored {
	case "stock":
		return instrumentclass.SecTypeStock
	case "option":
		return instrumentclass.SecTypeOption
	}
	return stored
}

func noticeValues(rows []store.AccountValue) []compute.NoticeValue {
	out := make([]compute.NoticeValue, 0, len(rows))
	for _, v := range rows {
		out = append(out, compute.NoticeValue{Tag: v.Tag, Value: v.Value, Currency: v.Currency})
	}
	return out
}
