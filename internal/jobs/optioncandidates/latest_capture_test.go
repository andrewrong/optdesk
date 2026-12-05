package optioncandidates

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A2
// Two captures of one contract on one day: the one received last wins, whatever its capture id sorts like.
func TestLatestCaptureByReceivedAtNotUuid(t *testing.T) {
	t.Parallel()
	older := time.Date(2026, 11, 6, 20, 0, 0, 0, time.UTC)
	newer := older.Add(30 * time.Minute)
	t.Run("eod", func(t *testing.T) {
		t.Parallel()
		e := newSrcEnv()
		e.underlying(7, "ABC")
		e.put(7, 11, "90")
		old := eodRowOf(7, 11, "2026-11-06", 1.00, 1.05, 40)
		old.CaptureID, old.ReceivedAt = "ffffffff-0000-4000-8000-000000000001", older
		now := eodRowOf(7, 11, "2026-11-06", 2.00, 2.05, 40)
		now.CaptureID, now.ReceivedAt = "00000000-0000-4000-8000-000000000001", newer
		e.eod = []contracts.OptionEod{old, now}
		e.run(t, false, entryFor("ABC", "cik:1", "91.5"))
		qs := e.inputOf("ABC").Quotes
		if len(qs) != 1 || qs[0].Bid != "2" {
			t.Fatalf("quotes %+v, want one with bid 2", qs)
		}
	})
	t.Run("open", func(t *testing.T) {
		t.Parallel()
		e := newSrcEnv()
		e.underlying(7, "ABC")
		e.put(7, 11, "90")
		now := openRowOf(7, 11, 1, 2.00, 2.05)
		now.CaptureID, now.ReceivedAt = "00000000-0000-4000-8000-000000000001", newer
		old := openRowOf(7, 11, 1, 1.00, 1.05)
		old.CaptureID, old.ReceivedAt = "ffffffff-0000-4000-8000-000000000001", older
		e.open = []contracts.OptionOpen{now, old}
		e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
		qs := e.inputOf("ABC").Quotes
		if len(qs) != 1 || qs[0].Bid != "2" {
			t.Fatalf("quotes %+v, want one with bid 2", qs)
		}
	})
}
