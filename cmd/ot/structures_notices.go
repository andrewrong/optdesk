package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
)

// noticeSummaryBlocks is the part of option_notices_page the structures list copies.
type noticeSummaryBlocks struct {
	Accounts []struct {
		Alias       string  `json:"alias"`
		CushionText *string `json:"cushion_text"`
		Notices     []struct {
			Severity string `json:"severity"`
		} `json:"notices"`
	} `json:"accounts"`
}

// structuresNotices is the Notices hook of the structures list: it builds option_notices_page for the day with the
// readers of the site and gives, per alias of that page, its margin usage text and its act and warn counts, so
// the list says what the notices page says. The demo profile has no hook.
func structuresNotices(a *app, rd siteReaders) func(context.Context, contracts.Day) (map[string]structures_page.AccountNotice, error) {
	if a.profile.Name == "demo" {
		return nil
	}
	return func(ctx context.Context, day contracts.Day) (map[string]structures_page.AccountNotice, error) {
		p, err := newNoticesPage(a, "ot-serve", noticesReaders{account: rd.noticeAccount, cands: rd.cands, earn: rd.earnings,
			sessions: rd.sessions, closes: noticeCloses(a, rd), marks: rd.marks})
		if err != nil {
			return nil, err
		}
		raw, err := p.Build(ctx, nil, day, time.Time{})
		if err != nil {
			return nil, fmt.Errorf("structures list notices: %w", err)
		}
		var page noticeSummaryBlocks
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("structures list notices: %w", err)
		}
		out := map[string]structures_page.AccountNotice{}
		for _, b := range page.Accounts {
			n := structures_page.AccountNotice{}
			if b.CushionText != nil {
				n.MarginText = structures_page.MarginTextOf(*b.CushionText)
			}
			for _, row := range b.Notices {
				switch row.Severity {
				case "act":
					n.ActCount++
				case "warn":
					n.WarnCount++
				}
			}
			out[b.Alias] = n
		}
		return out, nil
	}
}
