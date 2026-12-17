package option_candidates_page

import (
	"slices"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/store"
)

const (
	tierWideLimitID = "wide_spread_limit" // the tier id and the stored mark that puts a row in it
	markOIPrefix    = "open_interest:"
)

// hasWideLimitMark is whether the stored marks of the row carry wide_spread_limit.
func hasWideLimitMark(c store.Candidate) bool {
	marks, err := parseMarks(c.Marks)
	return err == nil && slices.Contains(marks, tierWideLimitID)
}

// splitWideLimit moves the rows of the Fits and Check buckets that carry the mark into a bucket of their own,
// placed after Check; the buckets are unchanged when no row carries it.
func splitWideLimit(buckets []bucket, rowOf map[string]store.Candidate) []bucket {
	var wide []string
	for i := range buckets[:2] {
		kept := buckets[i].keys[:0:0]
		for _, k := range buckets[i].keys {
			if hasWideLimitMark(rowOf[k]) {
				wide = append(wide, k)
			} else {
				kept = append(kept, k)
			}
		}
		buckets[i].keys = kept
	}
	if len(wide) == 0 {
		return buckets
	}
	out := slices.Clone(buckets[:2])
	out = append(out, bucket{id: tierWideLimitID, keys: wide})
	return append(out, buckets[2:]...)
}

// limitHintOf is the guidance for a row of the wide-spread tier, written from the marks the run stored (the
// spread, the yield at the bid and at the mid, the lowest limit price, the open interest); nil when a mark
// is missing or unreadable.
func limitHintOf(c store.Candidate, cur string) *string {
	marks, err := parseMarks(c.Marks)
	if err != nil {
		return nil
	}
	val := func(prefix string) string {
		for _, m := range marks {
			if v, ok := strings.CutPrefix(m, prefix); ok {
				return v
			}
		}
		return ""
	}
	spread, bid, mid := val("wide_spread_pct:"), val("wide_ann_bid:"), val("wide_ann_mid:")
	price, ok := moneyText(val("wide_limit_price:"), cur)
	if spread == "" || bid == "" || mid == "" || !ok {
		return nil
	}
	oi := val(markOIPrefix)
	if _, err := strconv.Atoi(oi); err != nil {
		oi = zhWideOIUnknown
	}
	line := zhWideLimSpread + spread + zhWideAnnBid + bid + zhWideAnnMid + mid + zhWideAdvice + price + zhWideOI + oi + zhWideLots
	return &line
}
