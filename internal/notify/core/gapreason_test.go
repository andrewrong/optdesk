package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
)

func sentGapLine(t *testing.T, g store.Gap) string {
	t.Helper()
	r := newRig(t, noon(), notify.Config{})
	r.src.SetGaps(g)
	if _, err := r.n.NotifyGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := r.sender.Texts()
	if len(sent) != 1 {
		t.Fatalf("sent %d texts, want 1", len(sent))
	}
	lines := strings.Split(sent[0], "\n")
	if len(lines) != 2 {
		t.Fatalf("text %q, want a header and one gap line", sent[0])
	}
	return lines[1]
}

func TestGapAlertAlwaysCarriesReason(t *testing.T) {
	// covers: A1
	t.Parallel()
	const prefix = "dataset fx_intraday day 2026-12-04 "
	cases := []struct {
		name string
		gap  store.Gap
		want string
	}{
		{"no reason and no error line", store.Gap{}, prefix + "reason unknown"},
		{"no reason, error line", store.Gap{ErrorLine: "boom"}, prefix + "unknown: boom"},
		{"stored reason", store.Gap{Reason: "window_passed"}, prefix + "window_passed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g := c.gap
			g.DatasetID, g.Day = "fx_intraday", "2026-12-04"
			if got := sentGapLine(t, g); !strings.HasPrefix(got, c.want) {
				t.Fatalf("line %q lacks prefix %q", got, c.want)
			}
		})
	}
}

func TestGapAlertActionLine(t *testing.T) {
	// covers: A2
	t.Parallel()
	const none, manual = "no action needed", "manual action needed"
	cases := []struct{ reason, want, not string }{
		{"window_passed", none, manual},
		{"outage", none, manual},
		{"retryable", none, manual},
		{"expired", manual, none},
		{"crashed_repeatedly", manual, none},
		{"", manual, none},
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			t.Parallel()
			got := sentGapLine(t, store.Gap{DatasetID: "d", Day: "2026-12-04", Reason: c.reason})
			if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
				t.Fatalf("line %q, want %q and not %q", got, c.want, c.not)
			}
		})
	}
}
