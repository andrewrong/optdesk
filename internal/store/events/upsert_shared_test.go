package events

import (
	"context"
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestRunUpsertShell(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	build := func() ([]stmt, []int, error) {
		return []stmt{{"a", nil}, {"b", nil}, {"c", nil}}, []int{0, 0, 1}, nil
	}
	db := &recDB{}
	if wc, err := runUpsert(ctx, db, 0, "x", build); err != nil || wc.Written != 0 || len(db.calls) != 0 {
		t.Errorf("empty: %+v %v %d calls", wc, err, len(db.calls))
	}
	wc, err := runUpsert(ctx, db, 2, "x", build)
	if err != nil || len(db.calls) != 1 || len(db.calls[0]) != 3 || wc.Written+wc.Unchanged != 2 {
		t.Errorf("run: %+v %v %v", wc, err, db.calls)
	}
	bad := errors.New("bad row")
	if _, err := runUpsert(ctx, db, 1, "x", func() ([]stmt, []int, error) { return nil, nil, bad }); !errors.Is(err, bad) || len(db.calls) != 1 {
		t.Errorf("build error: %v", err)
	}
}

func TestCheckRange(t *testing.T) {
	t.Parallel()
	if err := checkRange("2026-11-09", "2026-11-09"); err != nil {
		t.Errorf("equal days: %v", err)
	}
	for _, c := range [][2]contracts.Day{{"yesterday", "2026-11-09"}, {"2026-11-09", "soon"}, {"2026-11-10", "2026-11-09"}} {
		err := checkRange(c[0], c[1])
		var te contracts.TypedError
		if !errors.As(err, &te) || te.Kind() != contracts.Permanent {
			t.Errorf("%v: got %v; want Permanent", c, err)
		}
	}
}
