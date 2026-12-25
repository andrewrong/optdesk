package today_page

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// fallTo is how far the close must still fall to the top of the buy zone, in percent of the close.
func fallTo(c Company) float64 { return math.Max(0, (c.Close-c.Lines.BuyHigh)/c.Close*100) }

// nearestCompanies are the valued companies with a close, the ones inside the buy zone first, then by the fall
// still needed.
func nearestCompanies(all []Company) []Company {
	var out []Company
	for _, c := range all {
		if c.Lines != nil && c.Close > 0 {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Company) int { return cmp.Compare(fallTo(a), fallTo(b)) })
	return out[:min(len(out), maxNearest)]
}

func nearest(all []Company, reason string) nearestVM {
	out := nearestVM{Title: titleNearest, Reason: reason, Rows: []nearRowVM{}, Footnote: footNearest,
		Link: linkVM{linkCompanies, pathCompanies}}
	if reason != "" {
		return out
	}
	list := nearestCompanies(all)
	for _, c := range list {
		fall := fallTo(c)
		row := nearRowVM{Key: c.Key, Name: c.Name,
			Price:    fmt.Sprintf(priceAndZone, price(c.Close, c.Currency), price(c.Lines.BuyHigh, c.Currency)),
			Distance: distanceEntered, Width: "0"}
		if fall > 0 {
			row.Distance = fmt.Sprintf(distanceFall, fall)
			row.Width = fmt.Sprintf("%.1f", math.Min(100, fall/fullBar*100))
		}
		out.Rows = append(out.Rows, row)
	}
	out.Sentence = nearestSentence(list)
	return out
}

func nearestSentence(list []Company) string {
	if len(list) == 0 {
		return nearestNone
	}
	var in []string
	for _, c := range list {
		if fallTo(c) == 0 {
			in = append(in, c.Name)
		}
	}
	switch first := fallTo(list[0]); {
	case len(in) > 0:
		return fmt.Sprintf(nearestInZone, joinNames(in))
	case first > nearZone:
		return fmt.Sprintf(nearestFar, math.Floor(first))
	case len(list) == 1:
		return fmt.Sprintf(nearestOnly, list[0].Name)
	}
	return fmt.Sprintf(nearestClose, list[0].Name, math.Floor(fallTo(list[1])))
}
