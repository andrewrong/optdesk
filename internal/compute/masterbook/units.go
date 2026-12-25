package masterbook

import (
	"cmp"
	"math/big"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// thousandsBelow tells the unit of a filing apart: some filers give values in thousands of dollars, others in dollars.
// A filing whose median value per share is below it is in thousands. In all filings held on 2026-12-25 the medians of
// those in thousands were 0.0287 to 0.1710, and the lowest of those in dollars was 3.66.
const thousandsBelow = 1

// minShareRows is the number of rows of shares from which a filing tells its own unit; one with fewer, mostly an
// amendment that adds a few rows, takes the unit of another.
const minShareRows = 3

// unitsOf says for each filing of one CIK and quarter whether its values are in thousands of dollars. A filing with
// fewer than minShareRows rows of shares follows the last accepted one that has them; without such a one it goes by
// its own rows, and without any row of shares it is in dollars. All rows of a filing are read, those of other
// managers too.
func unitsOf(filings []Filing) []bool {
	prices := make([][]*big.Rat, len(filings))
	ref := -1
	for i, f := range filings {
		prices[i] = sharePrices(f)
		if len(prices[i]) >= minShareRows && (ref < 0 || acceptedAfter(f, filings[ref])) {
			ref = i
		}
	}
	out := make([]bool, len(filings))
	for i := range filings {
		own := prices[i]
		if len(own) < minShareRows && ref >= 0 {
			own = prices[ref]
		}
		out[i] = len(own) > 0 && median(own).Cmp(big.NewRat(thousandsBelow, 1)) < 0
	}
	return out
}

// acceptedAfter orders two filings by acceptance time, then by accession.
func acceptedAfter(a, b Filing) bool {
	return cmp.Or(a.AcceptedAt.Compare(b.AcceptedAt), cmp.Compare(a.Accession, b.Accession)) > 0
}

// sharePrices are value over amount of the rows of shares, ascending.
func sharePrices(f Filing) []*big.Rat {
	var out []*big.Rat
	for _, r := range f.Rows {
		if r.AmountType == "SH" && r.PutCall == "" && r.Amount > 0 {
			out = append(out, big.NewRat(r.ValueUSD, r.Amount))
		}
	}
	slices.SortFunc(out, (*big.Rat).Cmp)
	return out
}

// median is the median of the ascending values, of which there is at least one.
func median(sorted []*big.Rat) *big.Rat {
	n := len(sorted)
	sum := new(big.Rat).Add(sorted[(n-1)/2], sorted[n/2])
	return sum.Quo(sum, big.NewRat(2, 1))
}

// toDollars turns the values of the rows from thousands into dollars.
func toDollars(rows []masterchangeapi.Row) {
	for i := range rows {
		rows[i].ValueUSD *= 1000
	}
}
