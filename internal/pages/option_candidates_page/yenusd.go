package option_candidates_page

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// The dollar value beside each yen amount of the yen group (docs/GLOSSARY.md: a local-currency amount carries
// its dollar value). The stored and judged figures stay in yen; the page text only gets "(≈$x)" after each yen amount.

const (
	usdJPYPair = "USDJPY"
)

// yenAmountRe is one yen amount as moneyText writes it, with its sign in front of the symbol.
var yenAmountRe = regexp.MustCompile(`(-?)\x{a5}([0-9][0-9,]*)`)

// usdJPY is the USDJPY rate read for a day: its text and rate day, found false when there is none.
type usdJPY struct {
	rate  string
	day   contracts.Day
	found bool
}

// readUSDJPY reads the newest USDJPY rate on or before day; a nil FX reader or no rate gives found false.
func readUSDJPY(ctx context.Context, c Config, day contracts.Day) (usdJPY, error) {
	if c.FX == nil {
		return usdJPY{}, nil
	}
	r, found, err := c.FX.LatestFxRate(ctx, usdJPYPair, day)
	if err != nil {
		return usdJPY{}, fmt.Errorf("option_candidates_page: read %s rate: %w", usdJPYPair, err)
	}
	if !found {
		return usdJPY{}, nil
	}
	return usdJPY{rate: r.Rate, day: contracts.Day(r.RateDay.Format(dayLayout)), found: true}, nil
}

// usdText is the dollar value of a yen amount (digits with commas) at rate, whole dollars: "11,041".
func usdText(yen string, rate decimal.Decimal) (string, bool) {
	y, err := decimal.NewFromString(strings.ReplaceAll(yen, ",", ""))
	if err != nil {
		return "", false
	}
	return shared.GroupDigits(y.Div(rate).Round(0).String()), true
}

// annotateYen writes the dollar value after each yen amount of the yen group and the yen views of the page JSON
// and the rate with its day once in the notes. With a nil FX reader the page is unchanged; with no rate found it
// only gets the note that says so.
func annotateYen(ctx context.Context, c Config, page []byte, day contracts.Day) ([]byte, error) {
	if c.FX == nil {
		return page, nil
	}
	var parts map[string]json.RawMessage
	if err := json.Unmarshal(page, &parts); err != nil {
		return nil, fmt.Errorf("option_candidates_page: annotate yen: %w", err)
	}
	groups, hasYen, err := yenGroups(parts["groups"])
	if err != nil {
		return nil, err
	}
	_, hasList := parts["short_put_list_jpy"]
	_, hasTiers := parts["short_put_tiers_jpy"]
	if !hasYen && !hasList && !hasTiers {
		return page, nil
	}
	fx, err := readUSDJPY(ctx, c, day)
	if err != nil {
		return nil, err
	}
	note := yenNoFXNoteZh
	rate, perr := decimal.NewFromString(fx.rate)
	if fx.found && perr == nil && rate.IsPositive() {
		note = fmt.Sprintf(yenFXNoteZh, usdJPYPair, rate.StringFixed(2), fx.day)
		for i := range groups {
			if isYenGroup(groups[i]) {
				groups[i] = withUSD(groups[i], rate)
			}
		}
		for _, k := range []string{"short_put_list_jpy", "short_put_tiers_jpy"} {
			if raw, ok := parts[k]; ok {
				parts[k] = withUSD(raw, rate)
			}
		}
		if parts["groups"], err = json.Marshal(groups); err != nil {
			return nil, fmt.Errorf("option_candidates_page: annotate yen: %w", err)
		}
	}
	var notes []string
	if err := json.Unmarshal(parts["notes"], &notes); err != nil {
		return nil, fmt.Errorf("option_candidates_page: annotate yen notes: %w", err)
	}
	if parts["notes"], err = json.Marshal(append(notes, note)); err != nil {
		return nil, fmt.Errorf("option_candidates_page: annotate yen: %w", err)
	}
	return json.Marshal(parts)
}

// yenGroups splits the groups array; a group whose currency is JPY is marked by hasYen, and only those are annotated later.
func yenGroups(raw json.RawMessage) (groups []json.RawMessage, hasYen bool, err error) {
	if err := json.Unmarshal(raw, &groups); err != nil {
		return nil, false, fmt.Errorf("option_candidates_page: annotate yen groups: %w", err)
	}
	for _, g := range groups {
		if isYenGroup(g) {
			hasYen = true
		}
	}
	return groups, hasYen, nil
}

func isYenGroup(g json.RawMessage) bool {
	var head struct {
		Currency *string `json:"currency"`
	}
	return json.Unmarshal(g, &head) == nil && head.Currency != nil && *head.Currency == currencyJPY
}

// withUSD is raw with the dollar value after each yen amount.
func withUSD(raw json.RawMessage, rate decimal.Decimal) json.RawMessage {
	return yenAmountRe.ReplaceAllFunc(raw, func(m []byte) []byte {
		sub := yenAmountRe.FindSubmatch(m)
		usd, ok := usdText(string(sub[2]), rate)
		if !ok {
			return m
		}
		return []byte(string(m) + " (≈" + string(sub[1]) + "$" + usd + ")")
	})
}
