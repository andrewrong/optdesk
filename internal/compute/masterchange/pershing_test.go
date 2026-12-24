package masterchange_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A1
func TestPershingRealFilings(t *testing.T) {
	t.Parallel()
	q2 := original(rows(t, "pershing-2026q2.xml")...)
	supplement := amendment(0, "NEW HOLDINGS", rows(t, "pershing-2026q2-new-holdings.xml")...)
	supplement.AcceptedAt = q2.AcceptedAt.Add(24 * time.Hour)
	got := compute(t, masterchangeapi.Input{
		Quarters: []masterchangeapi.Quarter{
			{Period: "2026-06-30", Filings: []masterchangeapi.Filing{supplement, q2}},
			{Period: "2026-09-30", Filings: one(rows(t, "pershing-2026q3.xml")...)},
		},
		ExcludedCUSIPs: []string{"71531U102", "71531T105"},
	})

	if got.Version != "masters_rules_v1" {
		t.Errorf("version %q", got.Version)
	}
	prev, cur := got.Quarters[0], got.Quarters[1]
	if prev.V != 19316172772 || cur.V != 20338984364 {
		t.Errorf("V: got %d and %d", prev.V, cur.V)
	}
	if cur.Status != masterchangeapi.StatusOK || cur.A != "0.211926" {
		t.Errorf("Q3: status %q A %q", cur.Status, cur.A)
	}
	checkChanges(t, cur,
		want{"45866F", masterchangeapi.ActionNew, "0.049602", ""},
		want{"H01301", masterchangeapi.ActionNew, "0.046914", ""},
		want{"594918", masterchangeapi.ActionReduce, "-0.054015", ""},
		want{"42806J", masterchangeapi.ActionExit, "-0.001758", ""},
		want{"44267T", masterchangeapi.ActionUnchanged, "0.000000", ""},
	)
}
