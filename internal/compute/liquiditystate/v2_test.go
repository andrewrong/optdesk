package liquiditystate_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/compute/liquiditystate"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

// covers: A5
func TestRulesV2Fields(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("rules.json")
	mustNoErr(t, err)
	var m map[string]any
	mustNoErr(t, json.Unmarshal(b, &m))
	if m["rule_version"] != "liquidity-state-v2" || m["srf_used_usd"] != 1e9 || m["baseline_valid_days"] != 20.0 || m["baseline_margin_bp"] != 5.0 {
		t.Fatalf("rules %+v", m)
	}
	if _, err := liquiditystate.Default(); err != nil {
		t.Fatal(err)
	}
}

// covers: A1
func TestSRFSmallTestOperationIgnored(t *testing.T) {
	t.Parallel()
	f := newFixture()
	for _, d := range f.days() {
		f.spread(d, -2)
		f.set(api.RRPONTSYD, d, 120e9)
	}
	f.set(api.RPONTTLD, "2026-10-09", 0.5e9)
	r, err := liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	if anyFired(r, "srf_used") {
		t.Fatalf("srf_used fired: %+v", r.Evidence)
	}
	e, _ := find(r, "srf_used", "")
	if e.Threshold != "1000000000" {
		t.Fatalf("threshold %q", e.Threshold)
	}
	if !anyFired(r, "ample_srf_zero") || r.State != api.Ample {
		t.Fatalf("state %q evidence %+v", r.State, r.Evidence)
	}
	f.set(api.RPONTTLD, "2026-10-09", 1.5e9)
	r, err = liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	if !anyFired(r, "srf_used") || r.State != api.SomewhatTight {
		t.Fatalf("state %q", r.State)
	}
}

// covers: A2
func TestBaselineExpiresAfterValidDays(t *testing.T) {
	t.Parallel()
	// June baseline at -3bp; the first five days after 2026-09-30 (10-05..10-09) at +4bp.
	// The window ends 10-09; as-of days later are measured in non-calendar business days.
	setup := func(asOf string) api.Result {
		f := newFixture()
		for _, d := range []string{"2026-07-01", "2026-07-02", "2026-07-03", "2026-07-06", "2026-07-07"} {
			f.spread(d, -3)
		}
		for _, d := range []string{"2026-10-05", "2026-10-06", "2026-10-07", "2026-10-08", "2026-10-09"} {
			f.spread(d, 4)
		}
		f.extend(asOf, 1)
		r, err := liquiditystate.Evaluate(f.input())
		mustNoErr(t, err)
		return r
	}
	// 20 days after 10-09 is 11-06: still valid; 11-09 is the 21st: expired.
	r := setup("2026-11-06")
	if !anyFired(r, "baseline_after_quarter_end") || r.State != api.SomewhatTight {
		t.Fatalf("valid: state %q evidence %+v", r.State, r.Evidence)
	}
	r = setup("2026-11-09")
	e, ok := find(r, "baseline_after_quarter_end", "")
	if !ok || e.Fired || r.State != api.Normal || e.Note == "2026-09-30 vs 2026-06-30" {
		t.Fatalf("expired: state %q evidence %+v", r.State, r.Evidence)
	}
}

// covers: A3
func TestSRFCalendarAboveSomewhatTight(t *testing.T) {
	t.Parallel()
	f := newFixture()
	f.labels["2026-10-09"] = []fundingcalapi.Label{"treasury_settlement"}
	f.set(api.RPONTTLD, "2026-10-09", 23e9)
	f.spread("2026-10-09", 9)
	r, err := liquiditystate.Evaluate(f.input())
	mustNoErr(t, err)
	e, ok := find(r, "srf_calendar_above", "2026-10-09")
	if !ok || !e.Fired || e.Note != "treasury_settlement" {
		t.Fatalf("evidence %+v", r.Evidence)
	}
	if r.State != api.SomewhatTight {
		t.Fatalf("state %q", r.State)
	}
}
