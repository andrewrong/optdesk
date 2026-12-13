package fredseries

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
)

type edgeBroker struct{ broker.Broker }

type ibkrEdge struct {
	broker.HistoryClient
	queries []broker.BarQuery
	bars    []broker.Bar
	err     error
}

func (e *ibkrEdge) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	e.queries = append(e.queries, q)
	return e.bars, e.err
}

type nowClock struct{ t time.Time }

func (c nowClock) Now() time.Time { return c.t }

// vixJob builds the job over a router whose rank for VIXCLS is rank, with a fake FRED client and a fake IBKR
// history client at the network edge.
func vixJob(t *testing.T, rank []string, ids shared.Identifiers, fred *fakeSource, ib *ibkrEdge, log *slog.Logger) (contracts.Job, *fakeWriter) {
	t.Helper()
	clk := nowClock{time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)}
	r, err := shared.NewRouter(log, map[string]sources.Adapter{
		"fred": shared.NewFREDAdapter(fred, clk),
		"ibkr": shared.NewIBKRAdapter(edgeBroker{}, ib, ids, clk),
	}, []string{"fred"}, map[string][]string{"VIXCLS": rank})
	if err != nil {
		t.Fatal(err)
	}
	w := &fakeWriter{}
	j, err := New(shared.SeriesSource(r), w, clk)
	if err != nil {
		t.Fatal(err)
	}
	return j, w
}

var vixIdentifiers = identifierMap{{Kind: sources.KindSeries, Key: "VIXCLS"}: {
	SecType: "IND", Symbol: "VIX", Exchange: "CBOE", Currency: "USD", ConID: 13455763, Unit: "index_points",
}}

func vixFred(day string) *fakeSource {
	p := valOn(16.5, day)
	p.SeriesID, p.Source, p.Unit, p.SourceRevision = "VIXCLS", "fred", "index_points", day
	return &fakeSource{results: []fetchResult{{points: []contracts.SeriesPoint{p}}}}
}

func TestSeriesSwitchesSourceByConfig(t *testing.T) {
	t.Parallel()
	// covers: A3
	day := contracts.Day("2026-12-03")
	vixKeys := []contracts.ExpectedKey{{DatasetID: "obs.series_point", SubjectKey: "VIXCLS"}}
	ids := vixIdentifiers

	t.Run("fred first", func(t *testing.T) {
		t.Parallel()
		ib := &ibkrEdge{bars: []broker.Bar{{Day: "2026-12-03", Close: "17.9"}}}
		j, w := vixJob(t, []string{"fred"}, ids, vixFred("2026-12-03"), ib, slog.New(slog.DiscardHandler))
		if res := j.Run(context.Background(), day, vixKeys); res.Err != nil {
			t.Fatal(res.Err)
		}
		got := w.calls[0][0]
		if got.Source != "fred" || *got.Value != 16.5 || len(ib.queries) != 0 {
			t.Fatalf("point = %+v, ibkr queries = %d", got, len(ib.queries))
		}
	})
	t.Run("ibkr ranked first with an identifier", func(t *testing.T) {
		t.Parallel()
		fred := vixFred("2026-12-03")
		ib := &ibkrEdge{bars: []broker.Bar{{Day: "2026-12-03", Close: "17.9"}}}
		j, w := vixJob(t, []string{"ibkr", "fred"}, ids, fred, ib, slog.New(slog.DiscardHandler))
		res := j.Run(context.Background(), day, vixKeys)
		if res.Err != nil || res.Usable != 1 {
			t.Fatalf("result = %+v", res)
		}
		if len(w.calls) != 1 || len(w.calls[0]) != 1 || len(fred.plans) != 0 {
			t.Fatalf("calls = %v, fred plans = %d", w.calls, len(fred.plans))
		}
		got := w.calls[0][0]
		if got.SeriesID != "VIXCLS" || got.Source != "ibkr" || *got.Value != 17.9 || got.Unit != "index_points" ||
			got.Status != "present" || got.ObservationDate.Format("2006-01-02") != "2026-12-03" || got.PublishedAt.IsZero() {
			t.Fatalf("point = %+v", got)
		}
	})
	t.Run("ibkr ranked first without an identifier", func(t *testing.T) {
		t.Parallel()
		ib := &ibkrEdge{}
		j, w := vixJob(t, []string{"ibkr", "fred"}, identifierMap{}, vixFred("2026-12-03"), ib, slog.New(slog.DiscardHandler))
		if res := j.Run(context.Background(), day, vixKeys); res.Err != nil {
			t.Fatal(res.Err)
		}
		if got := w.calls[0][0]; got.Source != "fred" || len(ib.queries) != 0 {
			t.Fatalf("point = %+v, ibkr queries = %d", got, len(ib.queries))
		}
	})
}

func TestAdapterFallsBackToNextSource(t *testing.T) {
	t.Parallel()
	// covers: A4
	day := contracts.Day("2026-12-03")
	vixKeys := []contracts.ExpectedKey{{DatasetID: "obs.series_point", SubjectKey: "VIXCLS"}}
	ids := vixIdentifiers
	ib := &ibkrEdge{err: &kindErr{kind: contracts.Retryable}}
	var buf bytes.Buffer
	j, w := vixJob(t, []string{"ibkr", "fred"}, ids, vixFred("2026-12-03"), ib, slog.New(slog.NewTextHandler(&buf, nil)))
	res := j.Run(context.Background(), day, vixKeys)
	if res.Err != nil || res.Usable != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := w.calls[0][0]; got.Source != "fred" || *got.Value != 16.5 {
		t.Fatalf("point = %+v", got)
	}
	log := buf.String()
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "level=INFO") ||
		!strings.Contains(log, "failed=ibkr") || !strings.Contains(log, "next=fred") {
		t.Fatalf("log = %q", log)
	}
}

// identifierMap is a fixed set of identifier rows, for tests.
type identifierMap map[shared.IdentifierKey]shared.Identifier

// Lookup returns the row of the key, if any.
func (m identifierMap) Lookup(kind sources.SeriesKind, key string) (shared.Identifier, bool) {
	id, ok := m[shared.IdentifierKey{Kind: kind, Key: key}]
	return id, ok
}
