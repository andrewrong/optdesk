package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

type wirePlan struct {
	openquote.OptionOpenPlanStore
	livePlan
}

func (w wirePlan) Plan(ctx context.Context, d contracts.Day, slot string, ids ...int64) ([]contracts.OptionOpenItem, error) {
	return w.livePlan.Plan(ctx, d, slot, ids...)
}

type wireRefs struct {
	openquote.OptionContractStore
	liveRefs
}

func (w wireRefs) ListOptions(ctx context.Context, u int64) ([]openquote.OptionRef, error) {
	return w.liveRefs.ListOptions(ctx, u)
}

type viewInsts struct {
	liveInsts
	opened, closed *int
}

func (v viewInsts) Close() error { *v.closed++; return nil }

// covers: A4
func TestLiveWiresViewInstruments(t *testing.T) {
	t.Parallel()
	var opened, closed int
	a := &app{getenv: func(k string) string {
		if k == "OT_HOME" {
			return t.TempDir()
		}
		return ""
	}}
	a.deps.readEnv = func(string) (map[string]string, error) { return map[string]string{pagesDSNName: "dsn"}, nil }
	a.deps.dialBroker = func(context.Context, string, broker.Options) (broker.Broker, error) { return &liveBroker{}, nil }
	a.deps.openInstrumentView = func(context.Context, string) (instrumentView, error) {
		opened++
		return viewInsts{opened: &opened, closed: &closed}, nil
	}
	rd := siteReaders{plan: wirePlan{}, optContracts: wireRefs{}}
	l, closeLive, err := newLiveQuotes(t.Context(), a, &liveClock{t: liveNoon}, rd)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.d.Insts.(viewInsts); !ok || opened != 1 {
		t.Fatalf("Insts %T, opened %d, want the view reader opened once", l.d.Insts, opened)
	}
	closeLive()
	if closed != 1 {
		t.Fatalf("closed %d, want 1", closed)
	}
}
