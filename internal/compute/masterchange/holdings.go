package masterchange

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

const newHoldings = "NEW HOLDINGS"

// position is one CUSIP of the effective holdings of a quarter.
type position struct {
	issuer        string
	shares, value int64
	late          bool // every row comes from a NEW HOLDINGS supplement
}

// book is the effective holdings of a quarter by CUSIP, and their total value V.
type book struct {
	filed     bool // there is a full list: an original or a restatement
	positions map[string]position
	v         int64
}

func normalCUSIP(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// row is one row of the effective list.
type row struct {
	masterchangeapi.Row
	late bool
}

// effective replays the filings by acceptance: an original or a RESTATEMENT replaces the whole list, NEW HOLDINGS
// adds to it. A notice has no holdings, and without an original or restatement there is no list to add to.
// SEC gives no acceptance time for some filings; then the originals go first and the accession number orders the rest.
func effective(filings []masterchangeapi.Filing) (list []row, filed bool) {
	sorted := slices.Clone(filings)
	timed := !slices.ContainsFunc(sorted, func(f masterchangeapi.Filing) bool { return f.AcceptedAt.IsZero() })
	slices.SortStableFunc(sorted, func(a, b masterchangeapi.Filing) int {
		order := a.AcceptedAt.Compare(b.AcceptedAt)
		if !timed {
			order = cmp.Compare(amended(a), amended(b))
		}
		return cmp.Or(order, cmp.Compare(a.Accession, b.Accession))
	})
	for _, f := range sorted {
		if f.Form != "13F-HR" && f.Form != "13F-HR/A" {
			continue
		}
		late := f.AmendmentType == newHoldings
		if !late {
			list, filed = list[:0], true
		}
		for _, r := range f.Rows {
			list = append(list, row{Row: r, late: late})
		}
	}
	if !filed {
		return nil, false
	}
	return list, true
}

// amended is 0 for an original and 1 for an amendment.
func amended(f masterchangeapi.Filing) int {
	if f.AmendmentType == "" {
		return 0
	}
	return 1
}

// holdings builds the effective holdings of the filings from the share rows without an option mark,
// leaving out the excluded CUSIPs.
func holdings(filings []masterchangeapi.Filing, excluded map[string]bool) book {
	list, filed := effective(filings)
	b := book{filed: filed, positions: map[string]position{}}
	for _, r := range list {
		cusip := normalCUSIP(r.CUSIP)
		if r.AmountType != "SH" || r.PutCall != "" || r.Amount == 0 || excluded[cusip] {
			continue
		}
		p, seen := b.positions[cusip]
		p.issuer = r.Issuer
		p.late = r.late && (!seen || p.late)
		p.shares += r.Amount
		p.value += r.ValueUSD
		b.positions[cusip] = p
		b.v += r.ValueUSD
	}
	return b
}

// rows are the Holdings of the book, by CUSIP.
func (b book) rows() []masterchangeapi.Holding {
	var out []masterchangeapi.Holding
	for _, cusip := range slices.Sorted(maps.Keys(b.positions)) {
		p := b.positions[cusip]
		out = append(out, masterchangeapi.Holding{CUSIP: cusip, Issuer: p.issuer, Shares: p.shares, ValueUSD: p.value,
			Weight: text(ratio(p.value, b.v)), LateDisclosed: p.late})
	}
	return out
}

// check rejects a filing the rules cannot read. An amendment of unknown type could replace a whole list by a part.
func check(f masterchangeapi.Filing) error {
	switch f.Form {
	case "13F-HR", "13F-NT", "13F-NT/A":
	case "13F-HR/A":
		if f.AmendmentType != newHoldings && f.AmendmentType != "RESTATEMENT" {
			return invalid("filing %s: amendment type %q", f.Accession, f.AmendmentType)
		}
	default:
		return invalid("filing %s: form %q", f.Accession, f.Form)
	}
	for _, r := range f.Rows {
		if r.Amount < 0 || r.ValueUSD < 0 {
			return invalid("filing %s: negative amount or value", f.Accession)
		}
	}
	return nil
}
