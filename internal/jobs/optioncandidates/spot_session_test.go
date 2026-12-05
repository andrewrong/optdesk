package optioncandidates

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func spotOpenRow(id int, price float64, at string, ts *time.Time, received time.Time) contracts.OptionOpen {
	o := openRowOf(7, id, 1, 2.00, 2.05)
	o.SessionDay, o.UnderlyingPrice, o.UnderlyingEventTs, o.ReceivedAt = sd("2026-11-09"), &price, ts, received
	o.CaptureID = at
	return o
}

func utc(d string, h, m int) *time.Time {
	t := regular(d, h, m)
	return &t
}

// covers: A1
// The spot is the underlying_price of the capture of the option row itself, and only when its underlying_event_ts is in
// the regular session of the calendar of the job. Anything else leaves no spot: the row is blocked and marked
// no_spot. There is no older snapshot and no daily close behind it.
func TestSpotFromSameCaptureRegularSessionOnly(t *testing.T) {
	t.Parallel()
	recv := func(h, m int) time.Time { return *utc("2026-11-09", h, m) }
	type want struct {
		spot string // "" for none
		mark string
	}
	cases := []struct {
		name string
		open []contracts.OptionOpen
		eod  []contracts.OptionEod
		want want
	}{
		{"in session", []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", utc("2026-11-09", 14, 40), recv(14, 41))},
			nil, want{"101.5", "spot_open:2026-11-09"}},
		{"at the open", []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", utc("2026-11-09", 14, 30), recv(14, 41))},
			nil, want{"101.5", "spot_open:2026-11-09"}},
		{"after the close", []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", utc("2026-11-09", 21, 1), recv(21, 2))},
			nil, want{"", "no_spot"}},
		{"before the open", []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", utc("2026-11-09", 14, 29), recv(14, 41))},
			nil, want{"", "no_spot"}},
		{"no event time", []contracts.OptionOpen{spotOpenRow(11, 101.5, "a", nil, recv(14, 41))},
			nil, want{"", "no_spot"}},
		{"the newest capture is the one that counts", []contracts.OptionOpen{
			spotOpenRow(11, 99, "a", utc("2026-11-09", 14, 40), recv(14, 41)),
			spotOpenRow(11, 101.5, "b", utc("2026-11-09", 21, 5), recv(21, 6)),
		}, nil, want{"", "no_spot"}},
		{"eod chain in its session", nil, []contracts.OptionEod{eodSpotRow("2026-11-06", utc("2026-11-06", 20, 59))},
			want{"99", "spot_chain"}},
		{"eod chain after the close grace", nil, []contracts.OptionEod{eodSpotRow("2026-11-06", utc("2026-11-07", 1, 30))},
			want{"", "no_spot"}},
		{"eod chain with the event time of another day", nil, []contracts.OptionEod{eodSpotRow("2026-11-06", utc("2026-11-05", 20, 0))},
			want{"", "no_spot"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newSrcEnv()
			e.underlying(7, "ABC")
			e.put(7, 11, "90")
			e.open, e.eod = tc.open, tc.eod
			e.run(t, tc.open != nil, entryFor("ABC", "cik:1", "91.5"))
			r := e.rowOf(t, 11)
			if tc.want.spot == "" {
				if r.Spot != nil && *r.Spot != "" || r.Status != "blocked" {
					t.Errorf("spot %v status %s, want no spot and blocked", r.Spot, r.Status)
				}
			} else if r.Spot == nil || *r.Spot != tc.want.spot {
				t.Errorf("spot %v, want %s", r.Spot, tc.want.spot)
			}
			if !strings.Contains(r.Marks, `"`+tc.want.mark+`"`) {
				t.Errorf("marks %s, want %s", r.Marks, tc.want.mark)
			}
		})
	}
}

func eodSpotRow(d string, ts *time.Time) contracts.OptionEod {
	r := eodRowOf(7, 11, d, 1.7, 1.8, 40)
	r.UnderlyingEventTs = ts
	return r
}
