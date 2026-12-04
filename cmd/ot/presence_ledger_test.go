package main

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// marksLedger is an OpsLedger whose Present and Expected answer fixed values; the rest is unused.
type marksLedger struct {
	store.OpsLedger
	marks map[contracts.ExpectedKey]store.PresentStatus
	plan  []contracts.ExpectedKey
}

func (m marksLedger) Present(context.Context, contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	return m.marks, nil
}

func (m marksLedger) Expected(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return m.plan, "h", nil
}

func TestPresenceLedgerDecidesByRows(t *testing.T) {
	t.Parallel()
	day := contracts.Day("2026-12-03")
	bar := func(s string) contracts.ExpectedKey {
		return contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: s}
	}
	other := contracts.ExpectedKey{DatasetID: "calendar.hours", SubjectKey: "XNYS"}
	rows := func(_ context.Context, sql, from, to string) ([]presence.Row, error) {
		if !strings.Contains(sql, "rd.price_bar_r1") {
			return nil, nil
		}
		return []presence.Row{{Subject: "AAA", Day: "2026-12-03", Source: "ibkr", Value: "present"}}, nil
	}
	l := presenceLedger{
		OpsLedger: marksLedger{
			marks: map[contracts.ExpectedKey]store.PresentStatus{
				bar("BBB"): store.StatusPresent, // run marked done, no row
				other:      store.StatusPresent, // no registered table: the ledger's answer stays
				bar("CCC"): store.StatusNoValue,
			},
			plan: []contracts.ExpectedKey{bar("AAA"), bar("BBB")}, // AAA failed its run but has a row
		},
		pres: presence.New(rows),
	}
	got, err := l.Present(context.Background(), day)
	if err != nil {
		t.Fatal(err)
	}
	want := map[contracts.ExpectedKey]store.PresentStatus{
		bar("AAA"): store.StatusPresent, other: store.StatusPresent, bar("CCC"): store.StatusNoValue,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, st := range want {
		if got[k] != st {
			t.Errorf("%v: got %q, want %q", k, got[k], st)
		}
	}
}
