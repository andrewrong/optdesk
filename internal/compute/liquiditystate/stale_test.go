package liquiditystate_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/liquiditystate"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

func TestStaleByBusinessDays(t *testing.T) {
	t.Parallel()
	// covers: A3
	cases := []struct {
		name  string
		after string // newest DFF point
		stale bool
	}{
		{"3 business days old over a weekend", "2026-10-06", false}, // as of Fri 10-09: 07,08,09
		{"4 business days old", "2026-10-05", true},
		{"same day", "2026-10-09", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture()
			f.drop(api.DFF, c.after)
			r, err := liquiditystate.Evaluate(f.input())
			mustNoErr(t, err)
			if got := r.State == api.Unavailable; got != c.stale {
				t.Fatalf("unavailable=%v want %v, gaps %+v", got, c.stale, r.Gaps)
			}
		})
	}
}

func TestStaleMondayMorningWithFridayData(t *testing.T) {
	t.Parallel()
	// covers: A3
	f := newFixture()
	f.extend("2026-10-14", 1) // Wednesday
	f.drop(api.DFF, "2026-10-09")
	r, err := liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	if r.State == api.Unavailable {
		t.Fatalf("3 business days old must not be stale: %+v", r.Gaps)
	}
}

func TestRulesV3Fields(t *testing.T) {
	t.Parallel()
	// covers: A4
	r, err := liquiditystate.Default()
	mustNoErr(t, err)
	if r.RuleVersion != "liquidity-state-v3" || r.StaleBusinessDays != 3 {
		t.Fatalf("rules %+v", r)
	}
}
