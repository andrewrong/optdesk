package optioncandidates

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const outsideExpiry = contracts.Day("2026-11-10") // 1 day after runDay, below min_dte

// outsidePuts adds n puts outside the DTE window whose open rows have no quote (status 3).
func (e *srcEnv) outsidePuts(ul, n int) {
	for i := range n {
		id := int64(500 + i)
		e.terms[id] = store.OptionTerms{InstrumentID: id, Right: "P", Strike: "80", Multiplier: "100", ExpirationDate: outsideExpiry}
		e.open = append(e.open, openRowOf(ul, int(id), 3, 0, 0))
	}
}

func TestOpenRatioCountsWindowPutsOnly(t *testing.T) {
	t.Parallel()
	// covers: A1
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.fillUsable(7, 10)
	e.outsidePuts(7, 5)
	e.eod = []contracts.OptionEod{eodRowOf(7, 100, "2026-11-06", 1.5, 1.6, 40)}
	e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
	if in := e.inputOf("ABC"); in.ChainDay != runDay {
		t.Fatalf("chain day %s, want the open day %s", in.ChainDay, runDay)
	}
}

func TestOpenRatioWindowBelowStillUnusable(t *testing.T) {
	t.Parallel()
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.fillUsable(7, 5)
	for i := range 5 { // in the window, no quote
		id := int64(300 + i)
		e.put(7, id, "80")
		e.open = append(e.open, openRowOf(7, int(id), 3, 0, 0))
	}
	e.outsidePuts(7, 5)
	e.eod = []contracts.OptionEod{eodRowOf(7, 100, "2026-11-06", 1.5, 1.6, 40)}
	e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
	if in := e.inputOf("ABC"); in.ChainDay != priorDay {
		t.Fatalf("chain day %s, want the fallback day %s", in.ChainDay, priorDay)
	}
}
