package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/household_page"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
)

// noticeSummaryBlocks is the part of option_notices_page the structures list copies.
type noticeSummaryBlocks struct {
	Accounts []struct {
		Alias       string  `json:"alias"`
		CushionText *string `json:"cushion_text"`
		Notices     []struct {
			Severity string `json:"severity"`
			Facts    []struct {
				Label string `json:"label"`
			} `json:"facts"`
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

// householdMargin is the Margin hook of the household page: the margin usage text of each alias of the notices
// page, and whether one of its margin_usage notices is at the act level. The demo profile has no hook.
func householdMargin(a *app, rd siteReaders) func(context.Context, contracts.Day) (map[string]household_page.MarginNote, error) {
	if a.profile.Name == "demo" || a.deps.newOptionNotices == nil || a.deps.noticeParams == nil {
		return nil
	}
	return func(ctx context.Context, day contracts.Day) (map[string]household_page.MarginNote, error) {
		p, err := newNoticesPage(a, "ot-serve", noticesReaders{account: rd.noticeAccount, cands: rd.cands, earn: rd.earnings,
			sessions: rd.sessions, closes: noticeCloses(a, rd), marks: rd.marks})
		if err != nil {
			return nil, err
		}
		raw, err := p.Build(ctx, nil, day, time.Time{})
		if err != nil {
			return nil, fmt.Errorf("household margin: %w", err)
		}
		var page noticeSummaryBlocks
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("household margin: %w", err)
		}
		out := map[string]household_page.MarginNote{}
		for _, b := range page.Accounts {
			if b.CushionText == nil {
				continue
			}
			n := household_page.MarginNote{Text: structures_page.MarginTextOf(*b.CushionText)}
			for _, row := range b.Notices {
				n.Over = n.Over || (row.Severity == "act" && hasUsageFact(row.Facts))
			}
			out[b.Alias] = n
		}
		return out, nil
	}
}

func hasUsageFact(facts []struct {
	Label string `json:"label"`
}) bool {
	for _, f := range facts {
		if strings.Contains(f.Label, "Current usage") {
			return true
		}
	}
	return false
}
