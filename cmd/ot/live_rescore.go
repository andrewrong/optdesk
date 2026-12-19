package main

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// Design: R-optdesk-327. The refresh of a stock page recomputes the candidate rows of the symbols it pulled with the
// rule of the option_candidates job, so that the page shows the price and the advice of one moment.

// liveRescoreIn is what one recompute needs: the market and day of the symbol, the instant the refresh finished, the
// stored rows of the day (the run to carry over) and the reader that puts the refreshed quotes over the stored ones.
type liveRescoreIn struct {
	Market       liveMarket
	Day          contracts.Day
	Symbol       string
	UnderlyingID int
	At           time.Time
	Stored       []store.Candidate
	Open         openquote.OptionOpenReader
}

// liveRescoreFunc recomputes the short put rows of one symbol on the quotes of in.Open and returns the rows of the
// whole run, as optioncandidates.Rescore does.
type liveRescoreFunc func(ctx context.Context, in liveRescoreIn) ([]store.Candidate, error)

// newLiveRescore is the recompute of the refresh over the stores of the candidate job; the rule is the one of the
// job (US) or its currency form (JP). The stores carry no writer and no open reader: each call sets its own.
func newLiveRescore(st optioncandidates.CandidateStores, rule compute.OptionCandidates, jpRule optioncandapi.CurrencyRule) liveRescoreFunc {
	return func(ctx context.Context, in liveRescoreIn) ([]store.Candidate, error) {
		st := st
		st.Open = in.Open
		entries := []jobs.WatchEntry{entryOfRows(in)}
		prev := func(context.Context, contracts.Day) ([]store.Candidate, error) { return in.Stored, nil }
		if in.Market.name == "JP" {
			return optioncandidates.RescoreJP(ctx, st, jpRule, entries, in.At, in.Day, []string{in.Symbol}, prev)
		}
		return optioncandidates.Rescore(ctx, st, rule, entries, in.At, in.Day, []string{in.Symbol}, prev)
	}
}

// entryOfRows is the watch entry of the symbol as its stored rows say: the issuer and the buy and sale prices the
// last run of the job used.
func entryOfRows(in liveRescoreIn) jobs.WatchEntry {
	e := jobs.WatchEntry{Market: in.Market.name, Contract: broker.Contract{Symbol: in.Symbol, SecType: instrumentclass.SecTypeStock}}
	for _, r := range in.Stored {
		if r.UnderlyingID != in.UnderlyingID {
			continue
		}
		e.Issuer = r.Issuer
		if r.BuyPrice != nil {
			e.BuyPrice = *r.BuyPrice
		}
		if r.SalePrice != nil {
			e.SalePrice = *r.SalePrice
		}
		break
	}
	return e
}

// liveRescoreOf wires the recompute of `ot serve --live-quotes` over the chain, terms, names, earnings, account,
// session day and owner readers of the site and the rules of the candidate jobs. It is nil (the stored rows stay)
// when the site lacks a reader the job cannot do without or the deps hold no rule.
func liveRescoreOf(a *app, rd siteReaders) liveRescoreFunc {
	if a.deps.newCandidateRule == nil || rd.eod == nil || rd.catalog == nil || rd.terms == nil || rd.names == nil || rd.sessions == nil {
		return nil
	}
	st := optioncandidates.CandidateStores{
		OptionEod: rd.eod, Catalog: rd.catalog, Terms: rd.terms, Names: rd.names, Series: rd.series, Earnings: rd.earnings,
		Accounts: rd.noticeAccount, Aliases: rd.aliases, SessionDays: rd.sessions,
	}
	if rd.owner != nil {
		st.Overrides = ownerOverrides(rd.owner)
	}
	var jp optioncandapi.CurrencyRule
	if a.deps.newCurrencyRule != nil {
		jp = a.deps.newCurrencyRule()
	}
	return newLiveRescore(st, a.deps.newCandidateRule(), jp)
}

// liveJPCands is the yen candidate reader of the site, the cards of the Tokyo market; nil without one.
func liveJPCands(rd siteReaders) store.CandidateReader {
	if rd.candCur == nil {
		return nil
	}
	return jpCandidates{rd.candCur}
}
