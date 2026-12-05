package optioncandidates

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A7
// An open row with an empty currency is never read as USD: the name takes the eod chain, and the run logs how many
// open rows had no currency instead of dropping them silently.
func TestEmptyCurrencyRejectedNotUsd(t *testing.T) {
	t.Parallel()
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.put(7, 11, "90")
	o := openRowOf(7, 11, 1, 2.00, 2.05)
	o.Currency, o.SessionDay = "", sd("2026-11-09")
	e.open = []contracts.OptionOpen{o}
	e.eod = []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40)}
	_, lb := e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
	if !strings.Contains(lb.String(), "open_rows_empty_currency=1") {
		t.Errorf("log does not count the empty currency row:\n%s", lb.String())
	}
	if r := e.rowOf(t, 11); !strings.Contains(r.Marks, markEodFallback) {
		t.Errorf("marks %s: the empty-currency open row was used as USD", r.Marks)
	}
}
