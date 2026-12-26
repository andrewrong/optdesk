package optionledger

import (
	"context"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Fetched is the last day the stored fetches cover: the earliest of the newest ok fetches of every query of the
// required logins, or of every login with a source when none is required. False when one of those queries has none.
func (j *job) Fetched(ctx context.Context) (contracts.Day, bool, error) {
	anyRequired := slices.ContainsFunc(j.cfg.Logins, func(l FlexRun) bool { return l.Required })
	var through contracts.Day
	for _, l := range j.cfg.Logins {
		if (anyRequired && !l.Required) || (!anyRequired && l.Source == nil) {
			continue
		}
		for _, q := range l.QueryIDs {
			rec, found, err := j.stores.Read.LatestOkFetch(ctx, l.Name, q)
			if err != nil {
				return "", false, fmt.Errorf("optionledger: read the last fetch: %w", err)
			}
			if !found {
				return "", false, nil
			}
			if through == "" || rec.LastDay < through {
				through = rec.LastDay
			}
		}
	}
	return through, through != "", nil
}
