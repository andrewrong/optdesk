package structures_page

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	noticesHref = "/options/notices"
	noExpiry    = "-"
)

// accountSummary is one account of the overview: the margin usage text and the notice counts of the notices page.
type accountSummary struct {
	Alias       string  `json:"alias"`
	Title       string  `json:"title"`
	MarginText  *string `json:"margin_text"`
	ActCount    int     `json:"act_count"`
	WarnCount   int     `json:"warn_count"`
	NoticesHref string  `json:"notices_href"`
}

type pageLink struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// MarginTextOf is the margin usage line of the cushion text of a block of option_notices_page: the page writes the
// usage line after the cushion, and the list gives the same line. It is empty when the text has none.
func MarginTextOf(cushionText string) string {
	_, usage, ok := strings.Cut(cushionText, usageHead)
	if !ok {
		return ""
	}
	return usageHead + usage
}

// pageLinks are the pages that this one gathers, shown at its foot.
func pageLinks() []pageLink {
	return []pageLink{{Label: linkPnL, Href: "/options/pnl"}, {Label: linkSpreadLegs, Href: "/options/spread-legs"},
		{Label: linkTracking, Href: "/options/tracking"}}
}

// addAccounts adds the rows of the other aliases of c to vm and writes the accounts summary of each alias that has
// rows (main holds its rows already: mainCount). An alias that cannot be read is skipped and the page is partial.
func (c Config) addAccounts(ctx context.Context, vm *viewModel, scope string, mainCount int, day contracts.Day,
	base cells) (int, error) {
	counts := map[string]int{scope: mainCount}
	gaps := 0
	for _, other := range c.Aliases {
		if other == scope {
			continue
		}
		in, _, ids, err := c.loadIDs(ctx, other, day)
		if err != nil {
			vm.RunStatus = "partial"
			continue
		}
		res := c.Structures().Evaluate(in, compute.StructureParams{MarkMaxAgeSessions: markMaxAgeSessions,
			CaptureTarget: captureTarget, ExitDTE: exitDTE, CommissionDays: commissionDays})
		exDiv, err := c.exDividends(ctx, res, ids, day)
		if err != nil {
			vm.RunStatus = "partial"
			continue
		}
		cs := base
		cs.exDiv = exDiv
		gaps += fillRows(vm, res, cs, other)
		counts[other] = len(res.Structures) + len(res.Other)
	}
	var notices map[string]AccountNotice
	if c.Notices != nil {
		var err error
		if notices, err = c.Notices(ctx, day); err != nil {
			vm.RunStatus = "partial"
		}
	}
	for _, alias := range c.Aliases {
		if counts[alias] == 0 {
			continue
		}
		s := accountSummary{Alias: alias, Title: alias, NoticesHref: noticesHref}
		if n, ok := notices[alias]; ok {
			s.MarginText, s.ActCount, s.WarnCount = &n.MarginText, n.ActCount, n.WarnCount
		}
		vm.Accounts = append(vm.Accounts, s)
	}
	return gaps, nil
}

// sortRows orders the rows of every group by account (the order of aliases: main first), then by expiry; rows
// that tie keep their order.
func sortRows(vm *viewModel, aliases []string) {
	for i := range vm.Groups {
		rows := vm.Groups[i].Rows
		slices.SortStableFunc(rows, func(a, b row) int {
			if c := cmp.Compare(slices.Index(aliases, a.Account), slices.Index(aliases, b.Account)); c != 0 {
				return c
			}
			return cmp.Compare(expiryKey(a.ExpiryText), expiryKey(b.ExpiryText))
		})
	}
}

func expiryKey(text string) string {
	if text == noExpiry {
		return "9999-99-99"
	}
	return text
}

// dteOf is the days from day to the earliest expiry text, and false when the text is no date.
func dteOf(day contracts.Day, expiry string) (int, bool) {
	from, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return 0, false
	}
	to, err := time.Parse(dayLayout, expiry)
	if err != nil {
		return 0, false
	}
	return int(to.Sub(from).Hours() / 24), true
}

func dteText(day contracts.Day, expiry string) string {
	n, ok := dteOf(day, expiry)
	switch {
	case !ok:
		return noExpiry
	case n < 0:
		return dteExpiredText
	}
	return fmt.Sprintf(dteDaysFmt, n)
}

// hintOf is the one sentence about a structure: the earned ratio reached the capture target, or expiry is near.
func hintOf(s compute.Structure, day contracts.Day, expiry string) *string {
	target := s.CaptureParam
	if target == "" {
		target = captureTarget
	}
	earned, err1 := decimal.NewFromString(s.Figures.EarnedShare.Value)
	goal, err2 := decimal.NewFromString(target)
	if s.Figures.EarnedShare.Gap == "" && err1 == nil && err2 == nil && earned.Cmp(goal) >= 0 {
		return new(fmt.Sprintf(hintEarnedFmt, earned.Mul(decimal.NewFromInt(100)).Round(0).IntPart()))
	}
	if n, ok := dteOf(day, expiry); ok && n >= 0 && n <= exitDTE {
		return new(hintNearText)
	}
	return nil
}
