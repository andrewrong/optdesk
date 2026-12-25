package main

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/option_boards"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// tiersFunc is the type of option_boards.StockConfig.Tiers.
type tiersFunc = func(context.Context, contracts.Day) (map[int]option_boards.ContractTier, error)

// stockTiers is the judgement of the candidates page for the stock page: the same Config and rule over the stored
// short puts of a day (cands, without the live overlay, as the candidates page reads them). nil in the demo
// profile, where the candidates page judges nothing, and without a reader.
func stockTiers(a *app, rd siteReaders, cands store.CandidateReader, currency string, at time.Time) tiersFunc {
	if a.profile.Name == "demo" || cands == nil {
		return nil
	}
	return func(ctx context.Context, day contracts.Day) (map[int]option_boards.ContractTier, error) {
		rows, err := cands.Candidates(ctx, day, "short_put")
		if err != nil {
			return nil, fmt.Errorf("stored short puts of %s: %w", day, err)
		}
		readers := candidateReaders{FX: rd.fx}
		withTierReaders(a, rd, &readers)
		cfg := candidatesConfig(a.profile.Zone, "ot-serve", buildIDOf(version), "candidates", readers)
		judged, err := option_candidates_page.ContractTiers(ctx, cfg, rows, day, currency, at)
		if err != nil {
			return nil, err
		}
		out := make(map[int]option_boards.ContractTier, len(judged))
		for id, t := range judged {
			out[id] = option_boards.ContractTier(t)
		}
		return out, nil
	}
}
