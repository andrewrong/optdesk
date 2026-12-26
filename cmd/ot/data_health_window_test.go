package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A6
func TestSessionMissedWhileDownIsRecordedByTheWindowsOfTheJobs(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	in := dataHealthInput(t.Context(), a, dataHealthDay(), "2026-11-13", siteReaders{})
	if in.WindowEnd == nil {
		t.Fatal("the page has no end of the windows")
	}
	// New York is UTC-5 and Tokyo UTC+9 on the day. The open pulls end at their stop_after, the quotes a slot's grace
	// after the slot and the close pulls at the close.
	for _, tc := range []struct{ job, subject, want string }{
		{"option_open", "AAPL", "2026-11-13T15:30:00Z"},
		{"quote_snapshot", "0945", "2026-11-13T14:55:00Z"},
		{"quote_snapshot", "", "2026-11-13T20:40:00Z"},
		{"option_eod", "AAPL", "2026-11-13T21:00:00Z"},
		{"option_eod_jp", "7203", "2026-11-13T06:30:00Z"},
	} {
		end, ok := in.WindowEnd(t.Context(), tc.job, contracts.Day("2026-11-13"), tc.subject)
		if got := end.UTC().Format(time.RFC3339); !ok || got != tc.want {
			t.Errorf("%s %q ends %s (%v), want %s", tc.job, tc.subject, got, ok, tc.want)
		}
	}
	if _, ok := in.WindowEnd(t.Context(), "account_capture", "2026-11-13", "daily"); ok {
		t.Error("account_capture has a window of its own")
	}
}
