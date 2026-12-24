package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

func blank(t *testing.T, q masterchangeapi.QuarterResult, status masterchangeapi.Status) {
	t.Helper()
	if q.Status != status || q.Changes != nil || q.A != "" || q.M != "" || q.State != "" {
		t.Errorf("%s: got status %q changes %+v A %q M %q state %q, want %q and nothing else",
			q.Period, q.Status, q.Changes, q.A, q.M, q.State, status)
	}
}

// covers: A8
func TestNotComparableQuarters(t *testing.T) {
	t.Parallel()
	const missing, apart = masterchangeapi.StatusMissing, masterchangeapi.StatusNotComparable
	held := sh("ALPHA CORP", "111111101", 100, 100)
	notice := masterchangeapi.Filing{Accession: "n-1", Form: "13F-NT", AcceptedAt: accepted}
	for name, gap := range map[string][]masterchangeapi.Filing{
		"no filing":       nil,
		"notice only":     {notice},
		"supplement only": {amendment(1, "NEW HOLDINGS", held)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := compute(t, masterchangeapi.Input{Quarters: quarters(one(held), gap, one(held), one(held))})
			q := got.Quarters
			blank(t, q[0], apart) // no quarter before
			blank(t, q[1], missing)
			blank(t, q[2], apart)
			if q[1].V != 0 || q[1].Holdings != nil || q[2].V != 100 || len(q[2].Holdings) != 1 {
				t.Errorf("holdings: %+v %+v", q[1], q[2])
			}
			if q[3].Status != masterchangeapi.StatusOK || q[3].A != "0.000000" {
				t.Errorf("after the gap: %+v", q[3])
			}
		})
	}

	t.Run("a period left out", func(t *testing.T) {
		t.Parallel()
		in := masterchangeapi.Input{Quarters: quarters(one(held), one(held), one(held))}
		in.Quarters = []masterchangeapi.Quarter{in.Quarters[0], in.Quarters[2]}
		blank(t, compute(t, in).Quarters[1], apart)
	})

	t.Run("entity changed, and nothing of it enters M", func(t *testing.T) {
		t.Parallel()
		// Quarters 1 to 5 move 0.02; quarter 6 is another entity that moves everything; then 0.02 again.
		moves := []int64{10, 10, 10, 10, 10, 500, 10}
		in := masterchangeapi.Input{Quarters: turns(moves[:4]...)}
		q := compute(t, in).Quarters
		if q[4].State != masterchangeapi.StateUnavailable {
			t.Errorf("three comparable quarters before: %+v", q[4])
		}
		in = masterchangeapi.Input{Quarters: turns(moves...)}
		in.Quarters[6].EntityChanged = true
		q = compute(t, in).Quarters
		blank(t, q[6], apart)
		if q[7].M != "0.020000" || q[7].State != masterchangeapi.StateSteady {
			t.Errorf("after the change: M %q %q", q[7].M, q[7].State)
		}
		// With only four quarters before the last one, one of them not comparable, there is no M.
		in = masterchangeapi.Input{Quarters: turns(moves[:5]...)}
		in.Quarters[2].EntityChanged = true
		if last := compute(t, in).Quarters[5]; last.M != "" || last.State != masterchangeapi.StateUnavailable {
			t.Errorf("M from three: %+v", last)
		}
	})
}
