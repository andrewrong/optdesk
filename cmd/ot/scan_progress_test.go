package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

type spPlan struct{ bySlot map[string][]int }

func (p spPlan) PutPlan(context.Context, []contracts.OptionOpenItem) error { return nil }

func (p spPlan) Plan(_ context.Context, _ contracts.Day, slot string, _ ...int64) ([]contracts.OptionOpenItem, error) {
	var out []contracts.OptionOpenItem
	for _, id := range p.bySlot[slot] {
		out = append(out, contracts.OptionOpenItem{InstrumentID: id})
	}
	return out, nil
}

type spOpen struct{ ids []int }

func (o spOpen) OptionOpen(context.Context, contracts.Day) ([]contracts.OptionOpen, error) {
	var out []contracts.OptionOpen
	for _, id := range o.ids {
		out = append(out, contracts.OptionOpen{InstrumentID: id})
	}
	return out, nil
}

type spRuns struct{ runs []runview.Row }

func (r spRuns) RunsOn(context.Context, contracts.Day) ([]runview.Row, error) { return r.runs, nil }
func (spRuns) ReasonsOn(context.Context, contracts.Day) ([]runview.Reason, error) {
	return nil, nil
}
func (spRuns) NotWired(context.Context) ([]runview.Reason, error) { return nil, nil }

// covers: A5
func TestCandidatesSiteWiresScanProgress(t *testing.T) {
	t.Parallel()
	f := newCandidatesFixture(t, "")
	// The US plan (slot 0945) has three contracts of which one (id 11, and id 99 of another market) is stored; a US
	// batch of the open dataset is running. The JP plan (slot 0905) is empty.
	rd := siteReaders{cands: demoCandidates{},
		plan: spPlan{bySlot: map[string][]int{"0945": {11, 12, 13}}},
		open: spOpen{ids: []int{11, 99}},
		ext: map[string]any{siteOpsTodayKey: runview.Reader(spRuns{runs: []runview.Row{
			{Dataset: "obs.option_open", Key: "AAPL", Status: "running"},
			{Dataset: "obs.option_open.jp", Key: "2408", Status: "ok"},
		}})}}
	h := siteHandler(f.a, candidatesClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	if rec := candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute); rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	if f.gotAll.ScanProgress == nil {
		t.Fatal("no scan progress reader")
	}
	got := f.gotAll.ScanProgress(context.Background())
	var us bool
	for _, r := range got {
		switch r.Market {
		case "us":
			us = true
			if r.Planned != 3 || r.Captured != 1 || !r.Running {
				t.Errorf("us = %+v", r)
			}
		case "jp":
			if r.Planned != 0 || r.Running {
				t.Errorf("jp = %+v", r)
			}
		}
	}
	if !us {
		t.Fatalf("reads = %+v", got)
	}
}

type spStatusOpen struct{ status map[int]int }

func (o spStatusOpen) OptionOpen(context.Context, contracts.Day) ([]contracts.OptionOpen, error) {
	var out []contracts.OptionOpen
	for id, st := range o.status {
		out = append(out, contracts.OptionOpen{InstrumentID: id, Status: st})
	}
	return out, nil
}

// covers: A4
func TestScanProgressUsableCountsOkRowsOnly(t *testing.T) {
	t.Parallel()
	// Planned 11, 12, 13; row 11 is ok (status 1), 12 has no data (3), 99 is not planned.
	rd := scanProgressReader(spPlan{bySlot: map[string][]int{"0945": {11, 12, 13}}},
		spStatusOpen{status: map[int]int{11: 1, 12: 3, 99: 1}}, nil, candidatesClock.Now())
	if rd == nil {
		t.Fatal("no reader")
	}
	for _, r := range rd(context.Background()) {
		if r.Market == "us" && (r.Captured != 2 || r.Usable != 1) {
			t.Fatalf("us = %+v", r)
		}
	}
}
