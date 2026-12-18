package optioncandidates

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// batchEnv is two watched puts of one underlying, each quoted by an open row of the given slot and received_at.
func batchEnv(slotA string, recvA time.Time, slotB string, recvB time.Time) *srcEnv {
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.put(7, 11, "90")
	e.put(7, 12, "95")
	a := openRowOf(7, 11, 1, 2.00, 2.05)
	a.SessionDay, a.Slot, a.ReceivedAt = sd("2026-11-09"), slotA, recvA
	b := openRowOf(7, 12, 1, 3.00, 3.05)
	b.CaptureID = "o2"
	b.SessionDay, b.Slot, b.ReceivedAt = sd("2026-11-09"), slotB, recvB
	e.open = []contracts.OptionOpen{a, b}
	e.eod = []contracts.OptionEod{
		eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40), eodRowOf(7, 12, "2026-11-06", 2.7, 2.8, 40),
	}
	return e
}

// covers: A1
// One capture arrives in batches over 24 minutes and the run starts 10 minutes after its end: the first batch is 34
// minutes old by received_at and still not stale_quote.
func TestRunKeepsBatchesOfOneCapture(t *testing.T) {
	t.Parallel()
	runAt := fixedClock{}.Now()
	end := runAt.Add(-10 * time.Minute)
	e := batchEnv("0945", end.Add(-24*time.Minute), "0945", end)
	e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
	for _, id := range []int{11, 12} {
		if got := e.rowOf(t, id).Gates; strings.Contains(got, "stale_quote") {
			t.Errorf("instrument %d gates %s, want no stale_quote", id, got)
		}
	}
}

// covers: A2
// A quote of an earlier capture is stale_quote although that capture ended only 20 minutes before the run, when a
// later capture exists; the quote of the latest capture is not.
func TestOlderCaptureStillStale(t *testing.T) {
	t.Parallel()
	runAt := fixedClock{}.Now()
	e := batchEnv("0930", runAt.Add(-20*time.Minute), "0945", runAt.Add(-5*time.Minute))
	e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
	if got := e.rowOf(t, 11).Gates; !strings.Contains(got, "stale_quote") {
		t.Errorf("older capture gates %s, want stale_quote", got)
	}
	if got := e.rowOf(t, 12).Gates; strings.Contains(got, "stale_quote") {
		t.Errorf("latest capture gates %s, want no stale_quote", got)
	}
}
