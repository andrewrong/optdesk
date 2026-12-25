package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store"
)

// datedAccount holds positions by "alias|day" and fails on the day bad.
type datedAccount struct {
	store.AccountReader
	rows map[string][]store.Position
	bad  string
}

func (a datedAccount) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	if day == a.bad {
		return nil, errDatedAccount
	}
	return a.rows[alias+"|"+day], nil
}

var errDatedAccount = errors.New("down")

func TestHeldPositionsUnchangedAfterLatest(t *testing.T) {
	t.Parallel()
	at := func(symbol string) []store.Position {
		return []store.Position{{Symbol: symbol, SecType: "stock", Quantity: "1"}}
	}
	// A is found six days back (the last day looked at), B on the day itself, C only seven days back.
	held := map[string][]store.Position{
		"A|2026-11-04": at("SIXBACK"), "A|2026-11-03": at("OLDER"),
		"B|2026-11-10": at("TODAY"), "B|2026-11-09": at("YESTERDAY"),
		"C|2026-11-03": at("SEVENBACK"),
	}
	aliases := []string{"A", "B", "C"}
	now := time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC)
	readers := map[string]func(datedAccount) ([]store.Position, error){
		"site": func(a datedAccount) ([]store.Position, error) {
			return heldPositions(context.Background(), siteReaders{account: a, aliases: aliases}, now)
		},
		"job": func(a datedAccount) ([]store.Position, error) {
			h := &heldRowsJob{account: a, aliases: aliases, clk: fakeClock{now}, zone: time.UTC}
			return h.positions(context.Background())
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rows, err := read(datedAccount{rows: held})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range rows {
				got = append(got, p.Symbol)
			}
			if !slices.Equal(got, []string{"SIXBACK", "TODAY"}) {
				t.Fatalf("held = %v", got)
			}
			if rows, err = read(datedAccount{rows: held, bad: "2026-11-08"}); !errors.Is(err, errDatedAccount) || rows != nil {
				t.Fatalf("rows = %v err = %v", rows, err)
			}
		})
	}
}
