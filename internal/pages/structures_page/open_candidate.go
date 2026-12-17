package structures_page

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/shopspring/decimal"
)

// firstCandidateDay is the first day the candidate table keeps rows (rd.option_candidate_r1).
const firstCandidateDay = contracts.Day("2026-11-09")

type openCandidateItem struct {
	LegText string `json:"leg_text"`
	Text    string `json:"text"`
}

type openCandidates struct {
	Title string              `json:"title"`
	Items []openCandidateItem `json:"items"`
}

// openCandidatesOf is the judgment of the candidate page on the day each short leg of s was opened, read by
// matching the stored rows of that day; nil without a reader or a short leg. stocks is the instrument id of
// the underlying by symbol.
func openCandidatesOf(ctx context.Context, c Config, s compute.Structure, pos map[string]compute.LedgerPosition,
	stocks map[string]int64) (*openCandidates, error) {
	if c.Candidates == nil {
		return nil, nil
	}
	var items []openCandidateItem
	for _, l := range s.Legs {
		opened := pos[l.PositionID].OpenedOn
		if !strings.HasPrefix(l.Quantity, "-") || opened == "" {
			continue
		}
		text, err := openCandidateText(ctx, c.Candidates, s, l, opened, stocks[s.Underlying])
		if err != nil {
			return nil, err
		}
		items = append(items, openCandidateItem{LegText: clip(legLabel(l)), Text: clip(text)})
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &openCandidates{Title: openCandidatesTitle, Items: items}, nil
}

func legLabel(l compute.StructureLeg) string {
	right := "put"
	if l.Right == "C" {
		right = "call"
	}
	return openLegVerb + right + " " + priceText(l.Strike) + openLegExpiry + l.Expiry
}

func openCandidateText(ctx context.Context, r store.CandidateReader, s compute.Structure, l compute.StructureLeg,
	opened contracts.Day, underlyingID int64) (string, error) {
	if opened < firstCandidateDay {
		return openBeforeText, nil
	}
	kind, right := "short_put", "put"
	if l.Right == "C" {
		kind, right = "covered_call", "call"
	}
	rows, err := r.Candidates(ctx, opened, kind)
	if err != nil {
		return "", fmt.Errorf("structures_page: read %s rows of %s: %w", kind, opened, err)
	}
	for _, row := range rows {
		if sameContract(row, s.Alias, right, l, underlyingID) {
			return judgmentText(row), nil
		}
	}
	return openNotListedText, nil
}

func sameContract(row store.Candidate, alias, right string, l compute.StructureLeg, underlyingID int64) bool {
	if underlyingID == 0 || int64(row.UnderlyingID) != underlyingID || row.Right != right || string(row.Expiry) != l.Expiry {
		return false
	}
	if row.Alias != "" && row.Alias != alias {
		return false
	}
	a, err1 := decimal.NewFromString(row.Strike)
	b, err2 := decimal.NewFromString(l.Strike)
	return err1 == nil && err2 == nil && a.Equal(b)
}

// judgmentText writes the stored row: status, the blocking reasons, annualized yield, delta, IV, spot and rank.
func judgmentText(c store.Candidate) string {
	parts := []string{openStatusHead + statusText(c.Status)}
	if c.Status == "blocked" {
		if r := blockReasons(c.Gates); r != "" {
			parts = append(parts, openReasonHead+r)
		}
	}
	if c.AnnualizedYield != nil {
		if t, err := percentText(*c.AnnualizedYield); err == nil {
			parts = append(parts, openYieldHead+t)
		}
	}
	if c.Delta != nil {
		if d, err := decimal.NewFromString(*c.Delta); err == nil {
			parts = append(parts, "Delta "+d.Round(2).String())
		}
	}
	if c.Iv != nil {
		if t, err := percentText(*c.Iv); err == nil {
			parts = append(parts, "IV "+t)
		}
	}
	if c.Spot != nil {
		if d, err := decimal.NewFromString(*c.Spot); err == nil {
			parts = append(parts, openSpotHead+siteMoney(d))
		}
	}
	if c.Rank != nil {
		parts = append(parts, openRankHead+strconv.Itoa(*c.Rank))
	}
	return strings.Join(parts, openFieldSep)
}

func statusText(s string) string {
	switch s {
	case "ok":
		return openStatusOk
	case "blocked":
		return openStatusBlock
	}
	return openStatusOther
}

// blockReasons lists the reason of every blocking gate of the stored JSON text, in Chinese when known.
func blockReasons(text string) string {
	var gates []struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal([]byte(text), &gates) != nil {
		return ""
	}
	var out []string
	for _, g := range gates {
		if g.Status != "block" || g.Reason == "" {
			continue
		}
		if t, ok := gateReasonText(g.Reason); ok {
			out = append(out, t)
			continue
		}
		out = append(out, g.Reason)
	}
	return strings.Join(out, openReasonSep)
}

// gateReasonText is the Chinese text of a stored blocking reason.
func gateReasonText(reason string) (string, bool) {
	switch reason {
	case "earnings_before_expiry":
		return gateReasonEarningsBeforeExpiry, true
	case "no_fit":
		return gateReasonNoFit, true
	case "yield_below_cash":
		return gateReasonYieldBelowCash, true
	case "early_assignment_risk":
		return gateReasonEarlyAssignmentRisk, true
	case "no_currency":
		return gateReasonNoCurrency, true
	case "no_free_shares":
		return gateReasonNoFreeShares, true
	case "below_floor":
		return gateReasonBelowFloor, true
	case "no_quote":
		return gateReasonNoQuote, true
	case "no_bid":
		return gateReasonNoBid, true
	case "no_ask":
		return gateReasonNoAsk, true
	case "bad_quote":
		return gateReasonBadQuote, true
	case "small_bid_size":
		return gateReasonSmallBidSize, true
	case "wide_spread":
		return gateReasonWideSpread, true
	case "no_open_interest":
		return gateReasonNoOpenInterest, true
	case "low_open_interest":
		return gateReasonLowOpenInterest, true
	case "stale_quote":
		return gateReasonStaleQuote, true
	case "frozen_quote":
		return gateReasonFrozenQuote, true
	case "stale_chain":
		return gateReasonStaleChain, true
	}
	return "", false
}
