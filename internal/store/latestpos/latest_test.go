package latestpos_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/latestpos"
)

// account holds positions by day, fails on the day bad and records the days read.
type account struct {
	rows  map[string][]store.Position
	bad   string
	err   error
	asked []string
}

func (a *account) Positions(_ context.Context, _, day string) ([]store.Position, error) {
	a.asked = append(a.asked, day)
	if day == a.bad {
		return nil, a.err
	}
	return a.rows[day], nil
}

var cutoff = time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC) // a Monday

func held(symbol string) []store.Position { return []store.Position{{Symbol: symbol}} }

// covers: A1
func TestLatestPositionsLooksBack(t *testing.T) {
	t.Parallel()
	a := &account{rows: map[string][]store.Position{"2026-11-07": held("NEW"), "2026-11-06": held("OLD")}}
	day, rows, found, err := latestpos.Find(context.Background(), a, "main", cutoff, latestpos.Days(2))
	if err != nil || !found || day != "2026-11-07" || len(rows) != 1 || rows[0].Symbol != "NEW" {
		t.Fatalf("day = %q rows = %v found = %v err = %v", day, rows, found, err)
	}
}

// covers: A2
func TestLatestPositionsNoneWithinLimit(t *testing.T) {
	t.Parallel()
	a := &account{rows: map[string][]store.Position{"2026-11-06": held("TOOOLD")}}
	day, rows, found, err := latestpos.Find(context.Background(), a, "main", cutoff, latestpos.Days(2))
	if err != nil || found || day != "" || rows != nil {
		t.Fatalf("day = %q rows = %v found = %v err = %v", day, rows, found, err)
	}
	if want := []string{"2026-11-09", "2026-11-08", "2026-11-07"}; !slices.Equal(a.asked, want) {
		t.Fatalf("asked = %v", a.asked)
	}
}

// covers: A3
func TestLatestPositionsReturnsReadError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	a := &account{rows: map[string][]store.Position{"2026-11-07": held("NEW")}, bad: "2026-11-08", err: boom}
	_, rows, found, err := latestpos.Find(context.Background(), a, "main", cutoff, latestpos.Days(2))
	if !errors.Is(err, boom) || found || rows != nil {
		t.Fatalf("rows = %v found = %v err = %v", rows, found, err)
	}
}

// covers: A4
func TestLatestPositionsSessionLimit(t *testing.T) {
	t.Parallel()
	// Unordered, with a session after the cutoff; 11-07 and 11-08 are a weekend.
	sessions := []contracts.Day{"2026-11-05", "2026-11-10", "2026-11-09", "2026-11-04", "2026-11-06"}
	for _, tc := range []struct {
		name  string
		on    string
		found bool
		asked []string
	}{
		{"two sessions back over a weekend", "2026-11-05", true, []string{"2026-11-09", "2026-11-06", "2026-11-05"}},
		{"three sessions back is too far", "2026-11-04", false, []string{"2026-11-09", "2026-11-06", "2026-11-05"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := &account{rows: map[string][]store.Position{tc.on: held("A"), "2026-11-07": held("WEEKEND")}}
			day, _, found, err := latestpos.Find(context.Background(), a, "main", cutoff, latestpos.Sessions(2, sessions))
			if err != nil || found != tc.found || (found && string(day) != tc.on) || !slices.Equal(a.asked, tc.asked) {
				t.Fatalf("day = %q found = %v asked = %v err = %v", day, found, a.asked, err)
			}
		})
	}
	t.Run("a cutoff that is no session is not counted", func(t *testing.T) {
		t.Parallel()
		a := &account{}
		sunday := cutoff.AddDate(0, 0, -1)
		_, _, _, err := latestpos.Find(context.Background(), a, "main", sunday, latestpos.Sessions(2, sessions))
		if want := []string{"2026-11-06", "2026-11-05"}; err != nil || !slices.Equal(a.asked, want) {
			t.Fatalf("asked = %v err = %v", a.asked, err)
		}
	})
}
