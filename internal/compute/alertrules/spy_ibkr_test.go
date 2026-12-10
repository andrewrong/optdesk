package alertrules_test

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/alertrules"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A5
func TestSpyIvAlertsReadIbkr(t *testing.T) {
	t.Parallel()
	rules, err := alertrules.DefaultRules()
	if err != nil {
		t.Fatal(err)
	}
	// Only the IBKR readings of SPY exist: rank 0.85 and percentile 0.95 are past the high thresholds
	// (0.80 and 0.90) of the stored rules; the own readings are absent.
	values := map[string]string{"market.ivr_ibkr": "0.850000", "market.ivp_ibkr": "0.950000"}
	read := func(_ context.Context, name, kind, subj string, _, _ contracts.Day) ([]contracts.ReadingRecord, error) {
		v, ok := values[name]
		if !ok || kind != "underlying" || subj != "SPY" {
			return nil, nil
		}
		return []contracts.ReadingRecord{row(t, string(today), v, string(today))}, nil
	}
	res, err := alertrules.Evaluate(context.Background(), rules, read, today)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]string{}
	for _, r := range res {
		state[r.RuleID] = r.State
	}
	want := map[string]string{"spy_ivr_high": "fired", "spy_ivr_low": "clear", "spy_ivp_high": "fired", "spy_ivp_low": "clear"}
	for id, s := range want {
		if state[id] != s {
			t.Errorf("rule %s: state %q, want %q", id, state[id], s)
		}
	}
}
