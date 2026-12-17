package main

import (
	"context"
	"io"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

type wireResults struct{ strategyresult.Store }

func (wireResults) Results(context.Context, contracts.Day, string) ([]strategyresult.Row, error) {
	return nil, nil
}
func (wireResults) Close() error { return nil }

func TestRiskWireStress(t *testing.T) {
	// covers: A3
	t.Parallel()
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	var dsn string
	a.deps.openStrategyResults = func(_ context.Context, d string) (resultStore, error) { dsn = d; return wireResults{}, nil }
	open, found := siteOpeners[siteRiskResultsKey]
	if !found {
		t.Fatal("no opener of the risk results reader")
	}
	v, ok := open(t.Context(), a, func(io.Closer, error) bool { return true })
	if !ok || v == nil || dsn != "postgres://pages" {
		t.Fatalf("opener: %v %v dsn %q", v, ok, dsn)
	}
	cfg := riskConfig(a, siteReaders{ext: map[string]any{siteRiskResultsKey: v}})
	if cfg.StrategyResults == nil {
		t.Fatal("riskConfig passes no strategyresult reader")
	}
	if cfg := riskConfig(a, siteReaders{}); cfg.StrategyResults != nil {
		t.Fatal("a reader appears from nowhere")
	}
}

func TestRiskWireStressWithoutDSNOrOpener(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "OT_UNRELATED=1\n")
	a.deps.openStrategyResults = func(context.Context, string) (resultStore, error) { return wireResults{}, nil }
	open, found := siteOpeners[siteRiskResultsKey]
	if !found {
		t.Fatal("no opener of the risk results reader")
	}
	if v, ok := open(t.Context(), a, func(io.Closer, error) bool { return true }); !ok || v != nil {
		t.Fatalf("without the line: %v %v", v, ok)
	}
}
