package data_health_page

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

var (
	t0  = time.Date(2026, 11, 12, 14, 0, 0, 0, time.UTC)
	now = t0.Add(time.Hour)
)

// fakeRuns is the run reader of a test: the runs and the reasons of a day, never a write.
type fakeRuns struct {
	runs    []runview.Row
	reasons []runview.Reason
	err     error
}

func (f fakeRuns) RunsOn(context.Context, contracts.Day) ([]runview.Row, error) { return f.runs, f.err }
func (f fakeRuns) ReasonsOn(context.Context, contracts.Day) ([]runview.Reason, error) {
	return f.reasons, f.err
}
func (f fakeRuns) NotWired(context.Context) ([]runview.Reason, error) { return nil, f.err }

// buildOpen builds the whole page with the run reader and returns the JSON.
func buildOpen(t *testing.T, runs []runview.Row, reasons []runview.Reason) []byte {
	t.Helper()
	b, err := Build(context.Background(), Input{Now: now, Today: "2026-11-12", OptionOpen: fakeRuns{runs: runs, reasons: reasons}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type openPayload struct {
	OptionOpen *struct {
		Title string   `json:"title"`
		Day   string   `json:"day"`
		Notes []string `json:"notes"`
		Rows  []outRow `json:"rows"`
	} `json:"option_open"`
	Gaps []Gap `json:"gaps"`
}

func openOf(t *testing.T, b []byte) openPayload {
	t.Helper()
	var p openPayload
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

type outRow struct {
	Dataset    string  `json:"dataset"`
	Key        string  `json:"key"`
	Market     string  `json:"market"`
	Status     string  `json:"status"`
	ErrorCode  *string `json:"error_code"`
	ReasonCode *string `json:"reason_code"`
	ReturnedN  int     `json:"returned_n"`
	UsableN    int     `json:"usable_n"`
	Detail     *string `json:"detail"`
}

func rowsOf(t *testing.T, runs []runview.Row, reasons []runview.Reason) []outRow {
	t.Helper()
	p := openOf(t, buildOpen(t, runs, reasons))
	if p.OptionOpen == nil {
		t.Fatal("no option_open block")
	}
	return p.OptionOpen.Rows
}

func run(dataset, key, status string, at time.Time) runview.Row {
	return runview.Row{SessionDay: "2026-11-12", Dataset: dataset, Key: key, Status: status, FinishedAt: at}
}

func TestNewestRunPerKeyOnly(t *testing.T) {
	t.Parallel()
	var runs []runview.Row
	for i := range 40 {
		r := run("obs.option_open", "k1", "retryable", t0.Add(time.Duration(i)*time.Minute))
		r.Returned = i
		runs = append(runs, r)
	}
	runs = append(runs, run("obs.option_open", "k2", "ok", t0))
	// the newest of k1 comes first in the input: order must not matter
	runs[0], runs[39] = runs[39], runs[0]
	rows := rowsOf(t, runs, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Key != "k1" || rows[0].ReturnedN != 39 {
		t.Fatalf("k1 row = %+v", rows[0])
	}
}

func TestRunningRowIsSkipped(t *testing.T) {
	t.Parallel()
	runs := []runview.Row{
		run("obs.option_open", "k1", "retryable", t0),
		run("obs.option_open", "k1", "running", time.Time{}),
		run("obs.option_open", "k2", "running", time.Time{}),
	}
	rows := rowsOf(t, runs, nil)
	if len(rows) != 1 || rows[0].Key != "k1" || rows[0].Status != "retryable" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestReasonJoinedToRun(t *testing.T) {
	t.Parallel()
	r := run("obs.option_open", "k1", "no_value", t0)
	r.ErrorCode = "e1"
	reasons := []runview.Reason{
		{Dataset: "obs.option_open", Subject: "k1", Scope: "AAPL", Code: "no_chain", Detail: "d1"},
		{Dataset: "obs.option_open", Subject: "k1", Scope: "MSFT", Code: "no_close", Detail: "d2"},
		{Dataset: "obs.option_open", Subject: "other", Code: "no_spot", Detail: "x"},
		{Dataset: "obs.option_open.jp", Subject: "k1", Code: "no_spot", Detail: "y"},
	}
	rows := rowsOf(t, []runview.Row{r}, reasons)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	got := rows[0]
	if got.ReasonCode == nil || *got.ReasonCode != "no_chain" || got.ErrorCode == nil || *got.ErrorCode != "e1" {
		t.Fatalf("row = %+v", got)
	}
	if got.Detail == nil || *got.Detail != "AAPL: d1; MSFT: d2" {
		t.Fatalf("detail = %v", got.Detail)
	}
	bare := rowsOf(t, []runview.Row{run("obs.option_open", "k9", "ok", t0)}, reasons)
	if bare[0].ReasonCode != nil || bare[0].Detail != nil || bare[0].ErrorCode != nil {
		t.Fatalf("bare row = %+v", bare[0])
	}
}

func TestNotWiredRowHasKeyNameOnly(t *testing.T) {
	t.Parallel()
	reasons := []runview.Reason{
		{Day: runview.NotWiredDay, Dataset: runview.NotWiredDataset, Subject: "scheduler", Scope: "option_open",
			Code: "not_wired", Detail: "OT_PG_DSN_OPTION_OPEN"},
		{Day: runview.NotWiredDay, Dataset: runview.NotWiredDataset, Subject: "scheduler", Scope: "list",
			Code: "not_wired", Detail: "OT_PG_DSN_LIST"},
	}
	rows := rowsOf(t, nil, reasons)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for i, want := range []struct{ key, name string }{{"option_open", "OT_PG_DSN_OPTION_OPEN"}, {"list", "OT_PG_DSN_LIST"}} {
		r := rows[i]
		if r.Key != want.key || r.Status != "not_wired" || r.ReasonCode == nil || *r.ReasonCode != "not_wired" ||
			r.Detail == nil || *r.Detail != want.name {
			t.Fatalf("row %d = %+v", i, r)
		}
	}
}

func TestMarketFromDatasetSuffix(t *testing.T) {
	t.Parallel()
	var runs []runview.Row
	for _, d := range []string{"plan.option_open_item", "plan.option_open_item.jp", "obs.option_open", "obs.option_open.jp",
		"master.option_list", "master.option_list.jp", "master.option_contract", "master.option_contract.jp"} {
		runs = append(runs, run(d, "k", "ok", t0))
	}
	rows := rowsOf(t, runs, nil)
	if len(rows) != 8 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		want := "us"
		if strings.HasSuffix(r.Dataset, ".jp") {
			want = "jp"
		}
		if r.Market != want {
			t.Errorf("%s market = %s", r.Dataset, r.Market)
		}
	}
}

func TestOtherDatasetsNotListed(t *testing.T) {
	t.Parallel()
	runs := []runview.Row{
		run("obs.series_point", "k", "ok", t0),
		run("ops.not_wired", "scheduler", "ok", t0),
		run("obs.option_open_extra", "k", "ok", t0),
	}
	if rows := rowsOf(t, runs, nil); len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestNoRowsGivesEmptyBlock(t *testing.T) {
	t.Parallel()
	b := buildOpen(t, nil, nil)
	if !strings.Contains(string(b), `"rows":[]`) || !strings.Contains(string(b), `"day":"2026-11-12"`) {
		t.Fatalf("payload = %s", b)
	}
	validate(t, b)
}

func TestNoRunReaderLeavesTheBlockAbsentWithoutGap(t *testing.T) {
	t.Parallel()
	in := Input{Now: now, Today: "2026-11-12"}
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "option_open") {
		t.Fatalf("block present: %s", b)
	}
	in.OptionOpen = fakeRuns{}
	with := openOf(t, mustBuild(t, in))
	if without := openOf(t, b); len(with.Gaps) != len(without.Gaps) {
		t.Fatalf("gaps %v, without reader %v", with.Gaps, without.Gaps)
	}
}

func TestRunReaderErrorGivesGapAndNoBlock(t *testing.T) {
	t.Parallel()
	p := openOf(t, mustBuild(t, Input{Now: now, Today: "2026-11-12", OptionOpen: fakeRuns{err: errors.New("down")}}))
	if p.OptionOpen != nil || len(p.Gaps) != 2 || p.Gaps[1].Reason != "option_open_unavailable" {
		t.Fatalf("payload %+v", p)
	}
}

func mustBuild(t *testing.T, in Input) []byte {
	t.Helper()
	b, err := Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPayloadValidatesAgainstSchema(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 500)
	runs := []runview.Row{run("master.option_list.jp", "k", "ok", t0), run("obs.option_open", "k", "failed", t0)}
	runs[1].ErrorCode = "boom"
	reasons := []runview.Reason{
		{Dataset: "obs.option_open", Subject: "k", Scope: "A", Code: "no_chain", Detail: long},
		{Dataset: runview.NotWiredDataset, Subject: "scheduler", Scope: "list", Code: "not_wired", Detail: "OT_X"},
	}
	validate(t, buildOpen(t, runs, reasons))
}

func TestListJobReasonsShownOnItsRow(t *testing.T) {
	t.Parallel()
	for _, ds := range []string{"master.option_list", "master.option_list.jp"} {
		for _, code := range []string{"held_stale", "outside_range", "no_spot", "late_start"} {
			r := run(ds, "zone", "ok", t0)
			reasons := []runview.Reason{{Dataset: ds, Subject: "zone", Scope: "AAPL", Code: code, Detail: "d"}}
			rows := rowsOf(t, []runview.Row{r}, reasons)
			if len(rows) != 1 || rows[0].ReasonCode == nil || *rows[0].ReasonCode != code || rows[0].Detail == nil {
				t.Errorf("%s %s: rows = %+v", ds, code, rows)
			}
		}
	}
}

func TestRunRowSkipsFieldReasonsAsCode(t *testing.T) {
	t.Parallel()
	r := run("obs.option_open", "k1", "ok", t0)
	r.ReasonCode = "own"
	reasons := []runview.Reason{
		{Dataset: "obs.option_open", Subject: "k1", Code: "field_missing", Detail: "d1"},
		{Dataset: "obs.option_open", Subject: "k1", Code: "fields_complete", Detail: "d2"},
	}
	got := rowsOf(t, []runview.Row{r}, reasons)[0]
	if got.ReasonCode == nil || *got.ReasonCode != "own" || got.Detail == nil || *got.Detail != "d1; d2" {
		t.Fatalf("row = %+v", got)
	}
	r.ReasonCode = ""
	got = rowsOf(t, []runview.Row{r}, reasons)[0]
	if got.ReasonCode != nil || got.Detail == nil || *got.Detail != "d1; d2" {
		t.Fatalf("row = %+v", got)
	}
	reasons = append(reasons, runview.Reason{Dataset: "obs.option_open", Subject: "k1", Code: "no_chain"})
	if got = rowsOf(t, []runview.Row{r}, reasons)[0]; got.ReasonCode == nil || *got.ReasonCode != "no_chain" {
		t.Fatalf("row = %+v", got)
	}
}

func TestOptionOpenTitle(t *testing.T) {
	t.Parallel()
	p := openOf(t, buildOpen(t, nil, nil))
	if want := "\u4eca\u65e5\u671f\u6743\u5f00\u76d8\u8fd0\u884c Today's option-open runs"; p.OptionOpen.Title != want {
		t.Fatalf("title = %q, want %q", p.OptionOpen.Title, want)
	}
}
