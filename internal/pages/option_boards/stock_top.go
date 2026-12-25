package option_boards

import (
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// staleMark is the word after the time of a cached price that is stale.
// spotTimeLayout is the layout of the price time in the top bar text.
const spotTimeLayout = "2006-01-02 15:04"

// liveTimeLayout is the full pull time of a live price.
const liveTimeLayout = "2006-01-02 15:04:05"

const staleMark = zhX42

const (
	ivMissing = zhX43
	ivTail    = zhX44
)

// fillTop writes the stored parts of the top bar; the day change, quote and refresh fields have no source and
// stay null.
func fillTop(t *topBar, rows []stockRow, spot *shared.CurrentPrice, live bool, snap *quote, zone *time.Location, tokyo bool) error {
	if spot != nil && live && snap != nil {
		t.Spot = new(ZhSpotLabel + spot.Price + " · " + openWhen(*snap, zone, tokyo))
	} else if spot != nil && live {
		t.Spot = new(ZhSpotLabel + spot.Price + " · " + spot.At.In(zone).Format(liveTimeLayout) + ZhLiveMark)
	} else if spot != nil {
		t.Spot = new(zhX26 + spot.Price + " · " + spot.At.In(zone).Format(spotTimeLayout) + staleIf(spot.Stale))
	}
	t.IV = new(ivMissing)
	for _, r := range rows {
		if r.C.Rank == nil {
			continue
		}
		if r.C.Iv != nil {
			pct, err := shiftPercent(*r.C.Iv)
			if err != nil {
				return fmt.Errorf("option_boards: iv of instrument %d: %w", r.C.InstrumentID, err)
			}
			t.IV = new("IV " + pct + ivTail)
		}
		break
	}
	e, err := earningsWord(rows[0])
	if err != nil {
		return err
	}
	t.Earnings = new(zhX45 + e)
	return nil
}

func staleIf(stale bool) string {
	if stale {
		return staleMark
	}
	return ""
}

// earningsWord is "MM-DD" for a listed date, "none" for absent and "n/a" otherwise.
func earningsWord(r stockRow) (string, error) {
	switch {
	case r.C.EarningsState == "listed" && r.C.NextEarnings != nil:
		return monthDay(*r.C.NextEarnings)
	case r.C.EarningsState == "absent":
		return zhX8, nil
	}
	return gapText, nil
}
