package shared

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

func row(source, day string) sources.Row {
	return sources.Row{Kind: sources.KindSeries, Key: "VIXCLS", Day: contracts.Day(day), Values: map[string]string{"value": "17.5"}, Status: "ok", Source: source}
}

func newLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestRouterFallsBackAndLogsOneInfoLine(t *testing.T) {
	t.Parallel()
	// covers: A4
	first := &fakeAdapter{name: "ibkr", err: &kindErr{contracts.Retryable}}
	second := &fakeAdapter{name: "fred", rows: []sources.Row{row("fred", "2026-12-03")}}
	var buf bytes.Buffer
	r, err := NewRouter(newLogger(&buf), map[string]sources.Adapter{"ibkr": first, "fred": second}, []string{"ibkr", "fred"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS", From: "2026-12-01", To: "2026-12-03"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Source != "fred" {
		t.Fatalf("rows = %+v", rows)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "level=INFO") ||
		!strings.Contains(lines[0], "failed=ibkr") || !strings.Contains(lines[0], "next=fred") || !strings.Contains(lines[0], "VIXCLS") {
		t.Fatalf("log = %q", buf.String())
	}
}

func TestRouterSkipsUnservedWithoutLog(t *testing.T) {
	t.Parallel()
	first := &fakeAdapter{name: "ibkr", err: sources.ErrNotServed}
	second := &fakeAdapter{name: "fred", rows: []sources.Row{row("fred", "2026-12-03")}}
	var buf bytes.Buffer
	r, err := NewRouter(newLogger(&buf), map[string]sources.Adapter{"ibkr": first, "fred": second}, []string{"ibkr", "fred"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS", From: "2026-12-03", To: "2026-12-03"})
	if err != nil || len(rows) != 1 || rows[0].Source != "fred" || buf.Len() != 0 {
		t.Fatalf("rows=%+v err=%v log=%q", rows, err, buf.String())
	}
}

func TestRouterAllFailReturnsLastError(t *testing.T) {
	t.Parallel()
	last := &kindErr{contracts.Permanent}
	a := &fakeAdapter{name: "ibkr", err: &kindErr{contracts.Retryable}}
	b := &fakeAdapter{name: "fred", err: last}
	r, err := NewRouter(newLogger(&bytes.Buffer{}), map[string]sources.Adapter{"ibkr": a, "fred": b}, []string{"ibkr", "fred"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS"})
	if !errors.Is(err, last) {
		t.Fatalf("err = %v", err)
	}
}

func TestRouterRankPerKeyOverridesDefault(t *testing.T) {
	t.Parallel()
	ib := &fakeAdapter{name: "ibkr", rows: []sources.Row{row("ibkr", "2026-12-03")}}
	fr := &fakeAdapter{name: "fred", rows: []sources.Row{row("fred", "2026-12-03")}}
	r, err := NewRouter(newLogger(&bytes.Buffer{}), map[string]sources.Adapter{"ibkr": ib, "fred": fr},
		[]string{"fred"}, map[string][]string{"VIXCLS": {"ibkr", "fred"}})
	if err != nil {
		t.Fatal(err)
	}
	vix, _ := r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindSeries, Key: "VIXCLS"})
	dgs, _ := r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindSeries, Key: "DGS10"})
	if len(vix) != 1 || vix[0].Source != "ibkr" || len(dgs) != 1 || dgs[0].Source != "fred" {
		t.Fatalf("vix=%+v dgs=%+v", vix, dgs)
	}
}

func TestNewRouterRefusesUnknownName(t *testing.T) {
	t.Parallel()
	if _, err := NewRouter(newLogger(&bytes.Buffer{}), map[string]sources.Adapter{}, []string{"nope"}, nil); err == nil {
		t.Fatal("want an error for a rank naming no adapter")
	}
}
