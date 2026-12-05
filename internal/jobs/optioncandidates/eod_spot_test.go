package optioncandidates

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// eodNullTsRow is a stored eod row as written before underlying_event_ts existed: a positive price, no event time.
func eodNullTsRow(received time.Time) contracts.OptionEod {
	r := eodSpotRow("2026-11-06", nil)
	r.ReceivedAt = received
	return r
}

// runEodSpot runs one US entry on the eod chain of 2026-11-06 and returns its row.
func runEodSpot(t *testing.T, rows ...contracts.OptionEod) (spot string, blocked bool, marks string) {
	t.Helper()
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.put(7, 11, "90")
	e.eod = rows
	e.run(t, false, entryFor("ABC", "cik:1", "91.5"))
	r := e.rowOf(t, 11)
	if r.Spot != nil {
		spot = *r.Spot
	}
	return spot, r.Status == "blocked", r.Marks
}

// covers: A4
func TestEodRowNullEventTsPositivePriceNotBlocked(t *testing.T) {
	t.Parallel()
	spot, blocked, marks := runEodSpot(t, eodNullTsRow(regular("2026-11-06", 21, 5)))
	if blocked || spot != "99" || !strings.Contains(marks, `"spot_chain"`) {
		t.Fatalf("spot %q blocked %v marks %s, want 99, not blocked, spot_chain", spot, blocked, marks)
	}
}

// covers: A5
func TestEodSpotWindowIsChainDaySessionPlusCloseGrace(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ts   time.Time
		ok   bool
	}{
		{"before the open", regular("2026-11-06", 14, 29), false},
		{"at the open", regular("2026-11-06", 14, 30), true},
		{"at the close", regular("2026-11-06", 21, 0), true},
		{"after the close, in the grace", regular("2026-11-06", 22, 30), true},
		{"at the end of the grace", regular("2026-11-07", 1, 0), true},
		{"after the grace", regular("2026-11-07", 1, 1), false},
		{"run day, not chain day", regular("2026-11-09", 15, 0), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ts := tc.ts
			spot, blocked, marks := runEodSpot(t, eodSpotRow("2026-11-06", &ts))
			if tc.ok && (blocked || spot != "99") {
				t.Fatalf("spot %q blocked %v, want accepted", spot, blocked)
			}
			if !tc.ok && (!blocked || spot != "" || !strings.Contains(marks, `"no_spot"`)) {
				t.Fatalf("spot %q blocked %v marks %s, want no_spot and blocked", spot, blocked, marks)
			}
		})
	}
}

func TestEodChainWithoutAnyPriceStaysBlocked(t *testing.T) {
	t.Parallel()
	noPrice := eodSpotRow("2026-11-06", utc("2026-11-06", 20, 0))
	noPrice.UnderlyingPrice = nil
	zero := eodSpotRow("2026-11-06", nil)
	zero.UnderlyingPrice = new(float64(0))
	zero.ReceivedAt = regular("2026-11-06", 21, 5)
	spot, blocked, marks := runEodSpot(t, noPrice, zero)
	if !blocked || spot != "" || !strings.Contains(marks, `"no_spot"`) {
		t.Fatalf("spot %q blocked %v marks %s, want no_spot and blocked", spot, blocked, marks)
	}
}

func TestEodNullEventTsOutsideWindowStillBlocked(t *testing.T) {
	t.Parallel()
	for name, recv := range map[string]time.Time{
		"received on the run day":    regular("2026-11-09", 15, 0),
		"received after the grace":   regular("2026-11-07", 2, 0),
		"received before the open":   regular("2026-11-06", 13, 0),
		"received at the zero value": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spot, blocked, marks := runEodSpot(t, eodNullTsRow(recv))
			if !blocked || spot != "" || !strings.Contains(marks, `"no_spot"`) {
				t.Fatalf("spot %q blocked %v marks %s, want no_spot and blocked", spot, blocked, marks)
			}
		})
	}
}

// The open path keeps the regular session alone: no grace after the close.
func TestOpenPathWindowUnchanged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ts   *time.Time
		want bool
	}{
		"in session":            {utc("2026-11-09", 14, 40), true},
		"in the eod grace":      {utc("2026-11-09", 22, 0), false},
		"before the open":       {utc("2026-11-09", 14, 29), false},
		"no event time, in day": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSrcEnv()
			e.underlying(7, "ABC")
			e.put(7, 11, "90")
			e.open = []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", c.ts, regular("2026-11-09", 14, 41))}
			e.run(t, true, entryFor("ABC", "cik:1", "91.5"))
			r := e.rowOf(t, 11)
			if got := r.Spot != nil && *r.Spot == "101.5" && strings.Contains(r.Marks, `"spot_open:2026-11-09"`); got != c.want {
				t.Fatalf("spot %v status %s, accepted %v want %v", r.Spot, r.Status, got, c.want)
			}
		})
	}
}
