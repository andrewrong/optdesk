package option_candidates_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// ContractTier is what this page says of one short put: Tier is fits, check or grey; Reasons are the page's words
// for why it is not fits; Yield is the annualised yield at the bid as the page writes it, "" when it has none.
type ContractTier struct {
	Tier    string
	Reasons []string
	Yield   string
}

// ContractTiers judges the stored short puts rows of the data day as the page does, by instrument id. currency is ""
// for the US rows and JPY for the yen rows. A row in the wide-spread tier is one to check. Without a judge or rows
// the answer is empty.
func ContractTiers(ctx context.Context, c Config, rows []store.Candidate, day contracts.Day, currency string, at time.Time) (map[int]ContractTier, error) {
	j, err := judgeGroup(ctx, c, groupRead{day: day, rows: rows, cur: currency}, at)
	if err != nil || j == nil {
		return nil, err
	}
	out := make(map[int]ContractTier, len(rows))
	for i, r := range rows {
		v, ok := j.verdicts[tierKey(r, i)]
		if !ok {
			continue
		}
		id, grey := tierIDOf(v)
		t := ContractTier{Tier: id}
		if grey != "" {
			t.Tier, t.Reasons = legendGreyTier, []string{greySpecs[grey].keptLabel}
		}
		if id == tierCheckID {
			for _, code := range v.Badges {
				t.Reasons = append(t.Reasons, badgeOf(code, badgeToneInfo, r).Label)
			}
		}
		if grey == "" && hasWideLimitMark(r) {
			t.Tier, t.Reasons = tierCheckID, []string{tierWideLimitWord}
		}
		if v.YieldPct != "" {
			t.Yield = percentOf(v.YieldPct)
		}
		out[r.InstrumentID] = t
	}
	return out, nil
}
