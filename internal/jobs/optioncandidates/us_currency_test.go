package optioncandidates

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// curWriter is a candidate store that accepts rows only with their currency: a plain InsertCandidates is a
// null-currency write and is refused.
type curWriter struct {
	rows []candidatecur.Row
}

func (w *curWriter) InsertCandidates(context.Context, []store.Candidate) (int, error) {
	return 0, errors.New("row written without currency")
}

func (w *curWriter) InsertCandidatesIn(_ context.Context, rows []candidatecur.Row) (int, error) {
	w.rows = append(w.rows, rows...)
	return len(rows), nil
}

// covers: A4
func TestUsJobWritesCurrencyOnEveryRow(t *testing.T) {
	t.Parallel()
	e := newSrcEnv()
	e.underlying(7, "ABC")
	e.put(7, 11, "90")
	w := &curWriter{}
	st := e.stores(false)
	st.Candidates = w
	st.log = slog.New(slog.NewTextHandler(&logBuf{}, nil))
	e.eod = append(e.eod, eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40))
	j, err := New(st, e, []jobs.WatchEntry{entryFor("ABC", "cik:1", "91.5")}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(w.rows) == 0 {
		t.Fatal("no row written")
	}
	for _, r := range w.rows {
		if r.Currency != "USD" {
			t.Errorf("row %d currency %q, want USD", r.InstrumentID, r.Currency)
		}
	}
}
