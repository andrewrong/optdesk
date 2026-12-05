package optioncandidates

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

type fakeExclusions struct {
	rows []openquote.CaptureExclusion
	err  error
}

func (f fakeExclusions) CaptureExclusions(context.Context) ([]openquote.CaptureExclusion, error) {
	return f.rows, f.err
}

// covers: A8
// The captures of an instrument marked wrong from a session day are not used on or after that day: not as an open
// quote, not as an eod quote. Earlier captures and other instruments stay.
func TestScanSkipsExcludedCapture(t *testing.T) {
	t.Parallel()
	excl := func(id int64, from contracts.Day) fakeExclusions {
		return fakeExclusions{rows: []openquote.CaptureExclusion{{InstrumentID: id, FromSessionDay: from, Reason: "terms_changed"}}}
	}
	ids := func(e *srcEnv) map[string]bool {
		out := map[string]bool{}
		for _, q := range e.inputOf("ABC").Quotes {
			out[q.InstrumentID] = true
		}
		return out
	}
	t.Run("open rows", func(t *testing.T) {
		t.Parallel()
		e := newSrcEnv()
		e.underlying(7, "ABC")
		e.put(7, 11, "90")
		e.put(7, 12, "85")
		for _, id := range []int{11, 12} {
			o := openRowOf(7, id, 1, 2.00, 2.05)
			o.SessionDay = sd("2026-11-09")
			e.open = append(e.open, o)
		}
		st := e.stores(true)
		st.Exclusions = excl(11, "2026-11-09")
		runWith(t, e, st)
		if got := ids(e); got["11"] || !got["12"] {
			t.Fatalf("quotes %v, want only 12", got)
		}
	})
	t.Run("excluded from a later day keeps today", func(t *testing.T) {
		t.Parallel()
		e := newSrcEnv()
		e.underlying(7, "ABC")
		e.put(7, 11, "90")
		o := openRowOf(7, 11, 1, 2.00, 2.05)
		o.SessionDay = sd("2026-11-09")
		e.open = []contracts.OptionOpen{o}
		st := e.stores(true)
		st.Exclusions = excl(11, "2026-11-10")
		runWith(t, e, st)
		if got := ids(e); !got["11"] {
			t.Fatalf("quotes %v, want 11", got)
		}
	})
	t.Run("eod rows", func(t *testing.T) {
		t.Parallel()
		e := newSrcEnv()
		e.underlying(7, "ABC")
		e.put(7, 11, "90")
		e.put(7, 12, "85")
		e.eod = []contracts.OptionEod{eodRowOf(7, 11, "2026-11-06", 1.7, 1.8, 40), eodRowOf(7, 12, "2026-11-06", 1.7, 1.8, 40)}
		st := e.stores(false)
		st.Exclusions = excl(11, "2026-11-06")
		runWith(t, e, st)
		if got := ids(e); got["11"] || !got["12"] {
			t.Fatalf("quotes %v, want only 12", got)
		}
	})
}

func runWith(t *testing.T, e *srcEnv, st CandidateStores) {
	t.Helper()
	j, err := New(st, e, []jobs.WatchEntry{entryFor("ABC", "cik:1", "91.5")}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
}
