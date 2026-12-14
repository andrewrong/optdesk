package liquiditystate_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/liquiditystate"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

func TestLiquidityStateStaleInput(t *testing.T) {
	t.Parallel()
	// covers: A4
	cases := []struct {
		name   string
		mutate func(f *fixture)
		series string
		why    string
		day    string
	}{
		{"missing series", func(f *fixture) { f.drop(api.RRPONTSYD, "") }, api.RRPONTSYD, "missing", ""},
		{"stale series", func(f *fixture) { f.drop(api.DFF, "2026-10-01") }, api.DFF, "stale", "2026-10-01"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture()
			c.mutate(f)
			r, err := liquiditystate.Evaluate(f.input())
			mustNoErr(t, err)
			if r.State != api.Unavailable {
				t.Fatalf("state %q, want %q", r.State, api.Unavailable)
			}
			if len(r.Gaps) != 1 || r.Gaps[0].Series != c.series || r.Gaps[0].Why != c.why || string(r.Gaps[0].Day) != c.day {
				t.Fatalf("gaps %+v", r.Gaps)
			}
			if r.RuleVersion != "liquidity-state-v2" {
				t.Fatalf("rule version %q", r.RuleVersion)
			}
		})
	}
}

func TestLiquidityStateQuarterEndIsSeasonal(t *testing.T) {
	t.Parallel()
	// covers: A1
	f := newFixture()
	f.spread("2026-09-30", 25) // jump on the quarter-end day itself, back to +1bp the next day
	r, err := liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	if r.State != api.Normal {
		t.Fatalf("state %q, want %q; evidence %+v", r.State, api.Normal, r.Evidence)
	}
	e, ok := find(r, "calendar_seasonal", "2026-09-30")
	if !ok {
		t.Fatalf("no calendar evidence for 2026-09-30: %+v", r.Evidence)
	}
	if !e.Fired || e.Value != "25" || e.Series != api.SpreadName || e.Note != "quarter_end" {
		t.Fatalf("calendar evidence %+v", e)
	}
}

func TestLiquidityStateTightening(t *testing.T) {
	t.Parallel()
	// covers: A2
	// The last ten non-calendar days are 2026-09-22..09-28 and 10-05..10-09 (09-29..10-02 carry labels).
	hot := []string{"2026-09-22", "2026-09-23", "2026-09-24", "2026-09-25", "2026-09-28"}
	t.Run("five of ten is somewhat tight", func(t *testing.T) {
		t.Parallel()
		f := newFixture()
		for _, d := range hot {
			f.spread(d, 8)
		}
		f.spread("2026-09-30", 25) // a calendar day never counts
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		if r.State != api.SomewhatTight {
			t.Fatalf("state %q, want %q; evidence %+v", r.State, api.SomewhatTight, r.Evidence)
		}
		var fired []string
		for _, e := range r.Evidence {
			if e.Rule == "spread_above" && e.Fired {
				fired = append(fired, string(e.Day))
			}
		}
		if len(fired) != 5 || fired[0] != hot[0] || fired[4] != hot[4] {
			t.Fatalf("triggering days %v, want %v", fired, hot)
		}
	})
	t.Run("four of ten is normal", func(t *testing.T) {
		t.Parallel()
		f := newFixture()
		for _, d := range hot[:4] {
			f.spread(d, 8)
		}
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		if r.State != api.Normal {
			t.Fatalf("state %q, want %q", r.State, api.Normal)
		}
	})
}

func TestLiquidityStateTight(t *testing.T) {
	t.Parallel()
	// covers: A3
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   api.State
		rule   string // the evidence that must be fired when want is Tight
	}{
		{"SRF above 10bn on a non-calendar day", func(f *fixture) { f.set(api.RPONTTLD, "2026-10-09", 10.5e9) }, api.Tight, "srf_above"},
		{"SRF exactly 10bn is not above", func(f *fixture) { f.set(api.RPONTTLD, "2026-10-09", 10e9) }, api.SomewhatTight, ""},
		{"SRF above 10bn only on a calendar day", func(f *fixture) { f.set(api.RPONTTLD, "2026-09-30", 30e9) }, api.Normal, ""},
		{"DFF above IORB", func(f *fixture) { f.set(api.DFF, "2026-10-09", 4.16) }, api.Tight, "dff_above_iorb"},
		{"SOFR at the top of the target range", func(f *fixture) { f.spread("2026-10-09", 10) }, api.Tight, "sofr_at_target_upper"},
		{"three days above +15bp in a row", func(f *fixture) {
			for _, d := range []string{"2026-09-23", "2026-09-24", "2026-09-25"} {
				f.spread(d, 16)
			}
		}, api.Tight, "spread_run_above"},
		{"two days above +15bp is not a run", func(f *fixture) {
			f.spread("2026-09-23", 16)
			f.spread("2026-09-24", 16)
		}, api.Normal, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture()
			c.mutate(f)
			r, err := liquiditystate.Evaluate(f.input())
			mustNoErr(t, err)
			if r.State != c.want {
				t.Fatalf("state %q, want %q; evidence %+v", r.State, c.want, r.Evidence)
			}
			if c.rule == "" {
				return
			}
			if !anyFired(r, c.rule) {
				t.Fatalf("rule %s not fired in %+v", c.rule, r.Evidence)
			}
		})
	}
}

func TestLiquidityStateAmple(t *testing.T) {
	t.Parallel()
	ample := func(f *fixture) {
		for _, d := range f.days() {
			f.spread(d, -2)
			f.set(api.RRPONTSYD, d, 120e9)
		}
	}
	t.Run("below IORB, RRP clearly positive, no SRF", func(t *testing.T) {
		t.Parallel()
		f := newFixture()
		ample(f)
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		if r.State != api.Ample || !anyFired(r, "ample_sofr_below_iorb") || !anyFired(r, "ample_rrp_positive") {
			t.Fatalf("state %q evidence %+v", r.State, r.Evidence)
		}
	})
	t.Run("one day at IORB is only normal", func(t *testing.T) {
		t.Parallel()
		f := newFixture()
		ample(f)
		f.spread("2026-10-07", 0)
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		if r.State != api.Normal {
			t.Fatalf("state %q", r.State)
		}
	})
	t.Run("small RRP is only normal", func(t *testing.T) {
		t.Parallel()
		f := newFixture()
		ample(f)
		f.set(api.RRPONTSYD, "2026-10-09", 1e9)
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		if r.State != api.Normal {
			t.Fatalf("state %q", r.State)
		}
	})
}

func TestLiquidityStateBaselineAfterQuarterEnd(t *testing.T) {
	t.Parallel()
	// The first five non-calendar days after 2026-06-30 sit at -3bp, those after 2026-09-30 at +4bp:
	// neither is above +5bp, but the baseline rose by 7bp, more than the 5bp margin.
	f := newFixture()
	for _, d := range []string{"2026-07-01", "2026-07-02", "2026-07-03", "2026-07-06", "2026-07-07"} {
		f.spread(d, -3)
	}
	for _, d := range []string{"2026-10-05", "2026-10-06", "2026-10-07", "2026-10-08", "2026-10-09"} {
		f.spread(d, 4)
	}
	r, err := liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	if r.State != api.SomewhatTight || !anyFired(r, "baseline_after_quarter_end") {
		t.Fatalf("state %q evidence %+v", r.State, r.Evidence)
	}
	e, _ := find(r, "baseline_after_quarter_end", "")
	if e.Value != "4" || e.Threshold != "2" || e.Note != "2026-09-30 vs 2026-06-30" {
		t.Fatalf("evidence %+v", e)
	}
}
