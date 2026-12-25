package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

// todayItem is one thing to handle and the contracts it is about, each "<alias>|<contract>".
type todayItem struct {
	today_page.Decision
	about     string // the title of a notice, added to the item it merges into
	contracts []string
}

// todayItems are the structures to decide and the notices, as the home page takes them. A notice about a
// contract that already has an item joins it, so that one option is one thing to handle.
func todayItems(ctx context.Context, a *app, rd siteReaders, clk clock.Clock, day string) ([]today_page.Decision, error) {
	var items []todayItem
	if a.deps.structuresListPage != nil {
		got, err := todayDecisions(ctx, a, rd, clk, day)
		if err != nil {
			return nil, err
		}
		items = got
	}
	if a.deps.optionNoticesPage != nil {
		notices, err := todayNotices(buildNotices(ctx, a, clk, day, rd))
		if err != nil {
			return nil, err
		}
		for _, n := range notices {
			items = mergeNotice(items, n)
		}
	}
	var out []today_page.Decision
	for _, i := range items {
		out = append(out, i.Decision)
	}
	return out, nil
}

// mergeNotice adds n to the item about the same contract, or as an item of its own.
func mergeNotice(items []todayItem, n todayItem) []todayItem {
	for i := range items {
		same := func(c string) bool { return slices.Contains(n.contracts, c) }
		if !slices.ContainsFunc(items[i].contracts, same) {
			continue
		}
		items[i].Act = items[i].Act || n.Act
		items[i].Detail = strings.Trim(items[i].Detail+" · "+n.about, " ·")
		return items
	}
	return append(items, n)
}

// firstWord is the Chinese half of a two-language label.
func firstWord(label string) string {
	first, _, _ := strings.Cut(label, " ")
	return first
}

// todayNotices are the notices that ask for something, the ones to act on first.
func todayNotices(doc []byte, err error) ([]todayItem, error) {
	if err != nil {
		return nil, fmt.Errorf("notices: %w", err)
	}
	var page struct {
		Gaps []struct {
			Reason string `json:"reason"`
		} `json:"gaps"`
		Accounts []struct {
			Alias   string `json:"alias"`
			Notices []struct {
				Severity string `json:"severity"`
				Title    string `json:"title"`
				Contract string `json:"contract"`
				Expiry   string `json:"expiry"`
				Facts    []struct {
					Label string `json:"label"`
					Text  string `json:"text"`
				} `json:"facts"`
			} `json:"notices"`
		} `json:"accounts"`
	}
	if err := decodePage(doc, &page); err != nil {
		return nil, err
	}
	for _, g := range page.Gaps {
		if g.Reason == "no_reader" || g.Reason == "no_capture" {
			return nil, fmt.Errorf("notices: %s", g.Reason)
		}
	}
	var out []todayItem
	for _, severity := range []string{"act", "warn"} {
		for _, account := range page.Accounts {
			for _, n := range account.Notices {
				if n.Severity != severity {
					continue
				}
				who := n.Contract
				if who == "" || who == "—" {
					who = n.Expiry
				}
				facts := make([]string, 0, len(n.Facts))
				for _, f := range n.Facts {
					facts = append(facts, firstWord(f.Label)+" "+f.Text)
				}
				item := todayItem{Act: severity == "act",
					Title:  strings.TrimSpace(who + " " + firstWord(n.Title)),
					Detail: strings.Join(facts, " · "), about: firstWord(n.Title)}
				if n.Contract != "" && n.Contract != "—" {
					item.contracts = []string{account.Alias + "|" + n.Contract}
				}
				out = append(out, item)
			}
		}
	}
	return out, nil
}

// todayDecisions are the rows of the first group of the structures list, the ones to decide, with the legs of
// each from its detail page.
func todayDecisions(ctx context.Context, a *app, rd siteReaders, clk clock.Clock, day string) ([]todayItem, error) {
	doc, err := buildPositions(ctx, a, clk, day, rd, kindList, "", url.Values{})
	if err != nil {
		return nil, fmt.Errorf("structures: %w", err)
	}
	var page struct {
		Groups []struct {
			Rows []todayRow `json:"rows"`
		} `json:"groups"`
	}
	if err := decodePage(doc, &page); err != nil {
		return nil, err
	}
	if len(page.Groups) == 0 {
		return nil, nil
	}
	var out []todayItem
	for _, r := range page.Groups[0].Rows {
		legs, err := todayLegs(ctx, a, rd, clk, day, r)
		if err != nil {
			return nil, err
		}
		item := todayItem{Decision: decisionOf(r, legs, rd.aliasList()[0])}
		for _, l := range legs {
			item.contracts = append(item.contracts, r.Account+"|"+
				shared.ContractText(r.Symbol, l.ExpiryText, l.RightText, l.Strike.Value.String(), ""))
		}
		out = append(out, item)
	}
	return out, nil
}

// decisionOf is the thing to decide of a row; main is the account that goes without a name.
func decisionOf(r todayRow, legs []todayLeg, main string) today_page.Decision {
	s := today_page.Structure{Symbol: r.Symbol, Kind: r.KindText, Expiry: contracts.Day(r.ExpiryText), Why: r.HintText}
	for _, l := range legs {
		fields := strings.Fields(shared.ContractText(r.Symbol, r.ExpiryText, l.RightText, l.Strike.Value.String(), ""))
		s.Terms = append(s.Terms, fields[len(fields)-1]+" "+l.RightText)
	}
	if r.Account != main {
		s.Account = r.Account
	}
	return today_page.Decide(s)
}

// todayRow is what the page reads of a row of the structures list.
type todayRow struct {
	Symbol     string `json:"symbol"`
	Href       string `json:"href"`
	Account    string `json:"account"`
	KindText   string `json:"kind_text"`
	ExpiryText string `json:"expiry_text"`
	HintText   string `json:"hint_text"`
}

type todayLeg struct {
	RightText  string `json:"right_text"`
	ExpiryText string `json:"expiry_text"`
	Strike     struct {
		Value json.Number `json:"value"`
	} `json:"strike"`
}

// todayLegs are the legs of the detail page of a row; a leg the page shows as a gap is left out.
func todayLegs(ctx context.Context, a *app, rd siteReaders, clk clock.Clock, day string, r todayRow) ([]todayLeg, error) {
	if a.deps.structureDetailPage == nil {
		return nil, nil
	}
	id, err := url.PathUnescape(strings.TrimPrefix(r.Href, "/"+siteStructureRoutePrefix))
	if err != nil {
		return nil, fmt.Errorf("structure address %q: %w", r.Href, err)
	}
	doc, err := buildPositions(ctx, a, clk, day, rd, kindDetail, id, url.Values{siteAccountQuery: {r.Account}})
	if err != nil {
		return nil, fmt.Errorf("structure of %s: %w", r.Symbol, err)
	}
	var page struct {
		Legs []todayLeg `json:"legs"`
	}
	if err := decodePage(doc, &page); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(page.Legs, func(l todayLeg) bool { return l.Strike.Value == "" }), nil
}
