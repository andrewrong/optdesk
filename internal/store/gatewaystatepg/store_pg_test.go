//go:build pg

package gatewaystatepg

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

const (
	migrationFile = "0074_gateway_state.sql"
)

var nonIdent = regexp.MustCompile(`[^a-z0-9]+`)

// newDatabase makes a throwaway database with the roles and the migration, dropped in t.Cleanup.
func newDatabase(t *testing.T) string {
	t.Helper()
	return pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner"}, migrationFile)
}

// openStores returns a writer on the role ot_runner and a reader on the role ot_ro_pages of one new database.
func openStores(t *testing.T) (w, r *Store) {
	t.Helper()
	name := newDatabase(t)
	w, err := Open(context.Background(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	r, err = Open(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return w, r
}

func TestObserveSequence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, r := openStores(t)
	t0 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	steps := []struct {
		name      string
		down      bool
		at        time.Time
		wantDown  bool
		wantSince time.Time
		wantObs   time.Time
	}{
		{"insert", true, t0, true, t0, t0},
		{"same flag keeps since", true, t0.Add(time.Minute), true, t0, t0.Add(time.Minute)},
		{"flipped flag moves since", false, t0.Add(2 * time.Minute), false, t0.Add(2 * time.Minute), t0.Add(2 * time.Minute)},
		{"earlier at changes nothing", true, t0.Add(time.Minute), false, t0.Add(2 * time.Minute), t0.Add(2 * time.Minute)},
		{"earlier at, same flag, changes nothing", false, t0, false, t0.Add(2 * time.Minute), t0.Add(2 * time.Minute)},
	}
	for _, s := range steps {
		if err := w.Observe(ctx, "main", s.down, s.at); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		got, err := r.States(ctx)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: rows = %+v, %v", s.name, got, err)
		}
		g := got[0]
		if g.Alias != "main" || g.Down != s.wantDown || !g.Since.Equal(s.wantSince) || !g.ObservedAt.Equal(s.wantObs) {
			t.Errorf("%s: got %+v, want down=%v since=%v observed=%v", s.name, g, s.wantDown, s.wantSince, s.wantObs)
		}
	}
}

func TestStatesOrderedByAlias(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, r := openStores(t)
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	for _, a := range []string{"wife", "main", "alt"} {
		if err := w.Observe(ctx, a, false, at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.States(ctx)
	if err != nil || len(got) != 3 || got[0].Alias != "alt" || got[1].Alias != "main" || got[2].Alias != "wife" {
		t.Fatalf("rows = %+v, %v", got, err)
	}
}
