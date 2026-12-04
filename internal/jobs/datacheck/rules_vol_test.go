package datacheck

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

type volProbe struct {
	finding.Probe
	divs []finding.VolDivergence
}

func (p *volProbe) VolDivergences(context.Context, contracts.Day, contracts.Day) ([]finding.VolDivergence, error) {
	return p.divs, nil
}

// covers: A7
func TestDatacheckVolDivergenceFinding(t *testing.T) {
	t.Parallel()
	probe := &volProbe{divs: []finding.VolDivergence{{Metric: "VIX", Day: "2026-11-25", BasisPoints: 100}}}
	in := wrongInput(probe)

	got, err := ruleVolDivergence(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want one", got)
	}
	f := got[0]
	if f.Rule != finding.RuleVolDivergence || f.Day != "2026-11-25" || f.Subject != "VIX" ||
		len(f.Evidence) != 1 || f.Evidence[0] != (finding.Count{Name: "diverged", N: 100}) {
		t.Errorf("finding = %+v", f)
	}

	// The finding goes through the job and its one announcement.
	out := &fakeOut{markNew: true}
	ann := &fakeAnn{}
	rule := Rule{ID: finding.RuleVolDivergence, Run: ruleVolDivergence}
	j, err := newWithRules(Stores{Cov: &fakeCov{days: map[string][]coverage.Session{"XNYS": sessions("2026-11-25")}},
		Probe: probe, Out: out, Announce: ann}, clockwork.NewFakeClockAt(time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)), []Rule{rule})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), checkDay, nil); res.Err != nil {
		t.Fatalf("run: %+v", res)
	}
	if len(ann.texts) != 1 || !strings.Contains(ann.texts[0], "波动率来源分歧") || !strings.Contains(ann.texts[0], "VIX") {
		t.Errorf("announcements = %q, want one naming the divergence", ann.texts)
	}
	if len(out.noticed) != 1 {
		t.Errorf("noticed = %v, want one", out.noticed)
	}
}
