package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

func dffContract() completeness.Contract {
	return completeness.Contract{
		Dataset: "fred",
		Expected: completeness.Expected{
			Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily, Start: "2026-11-02",
			Subjects: []completeness.Subject{{ID: "DFF", Start: "2026-11-02"}},
		},
		Fetch: completeness.Fetch{Source: "fred"},
		Class: completeness.ClassFREDDaily,
	}
}

func TestGapDrivenBackfillWiring(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	key := contracts.ExpectedKey{DatasetID: "fred", SubjectKey: "DFF"}
	tests := []struct {
		name string
		rows []completeness.Stored
		want reconcile.KeyState
	}{
		{"store has no value", nil, reconcile.KeyOpen},
		{"store has the value", []completeness.Stored{{
			Key: completeness.Key{Dataset: "fred", Subject: "DFF", Day: "2026-11-04"}, Source: "fred",
			FetchedAt: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Status: completeness.StatusOK, Value: "4.1",
		}}, reconcile.KeyFilled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := observationmem.NewMemory(nil)
			if err := st.WriteRaw(ctx, tc.rows); err != nil {
				t.Fatal(err)
			}
			g := gapReaderOf(st, []completeness.Contract{dffContract()})
			got, err := g.KeyStates(ctx, "2026-11-04")
			if err != nil {
				t.Fatal(err)
			}
			if got[key] != tc.want {
				t.Fatalf("state %q, want %q", got[key], tc.want)
			}
		})
	}
}

func TestLedgerPresentIgnoredWithoutContracts(t *testing.T) {
	t.Parallel()
	if g := gapReaderOf(observationmem.NewMemory(nil), nil); g != nil {
		t.Fatalf("no contract must leave the ledger in charge, got %v", g)
	}
	if g := gapReaderOf(nil, []completeness.Contract{dffContract()}); g != nil {
		t.Fatalf("no store must leave the ledger in charge, got %v", g)
	}
}

func TestPageGapReaderWiring(t *testing.T) {
	t.Parallel()
	st := observationmem.NewMemory(nil)
	ct := completeness.Contract{Dataset: householdGapDataset}
	tests := []struct {
		name string
		src  observationSource
		cs   []completeness.Contract
		want bool
	}{
		{"no source", nil, []completeness.Contract{ct}, false},
		{"no contract", st, nil, false},
		{"both", st, []completeness.Contract{ct}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := pageGapReader(tt.src, tt.cs) != nil; got != tt.want {
				t.Fatalf("reader present = %v, want %v", got, tt.want)
			}
		})
	}
}
