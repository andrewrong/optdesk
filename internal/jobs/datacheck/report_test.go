package datacheck

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

const reportDay = contracts.Day("2026-11-25")

type memLog struct {
	mu   sync.Mutex
	recs map[string]ReportRecord
}

func (l *memLog) Get(_ context.Context, m string, d contracts.Day) (ReportRecord, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.recs[m+"/"+string(d)]
	return r, ok, nil
}
func (l *memLog) Put(_ context.Context, r ReportRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.recs == nil {
		l.recs = map[string]ReportRecord{}
	}
	l.recs[r.Market+"/"+string(r.Day)] = r
	return nil
}

type fakeQuality struct{ rows []DatasetQuality }

func (f fakeQuality) Quality(context.Context, QualityQuery) ([]DatasetQuality, error) {
	return f.rows, nil
}

func cleanQuality() []DatasetQuality {
	return []DatasetQuality{
		{Dataset: "option_open", Rows: 100, Instruments: 20, Batches: []BatchQuality{{Batch: "b1", Rows: 100}}},
		{Dataset: "quote_snapshot", Rows: 200, Instruments: 20, Batches: []BatchQuality{{Batch: "b2", Rows: 200}}},
	}
}

// reportJob builds the instance of market m over the cells, quality rows, gaps and announcer of a test.
func reportJob(t *testing.T, cells []coverage.Cell, q []DatasetQuality, probe finding.Probe, ann Announcer, log ReportLog) contracts.Job {
	t.Helper()
	cov := &cellCov{cells: cells}
	cov.days = map[string][]coverage.Session{"XNYS": sessions("2026-11-24"), "XTKS": sessions("2026-11-24")}
	if probe == nil {
		probe = quietProbe{}
	}
	st := Stores{
		Cov: cov, Probe: probe, Out: &fakeOut{}, Announce: ann,
		Expected: []ExpectedDataset{{"obs.price_bar", "XNYS"}, {"obs.option_open", "XNYS"}, {"jp.price_bar", "XTKS"}},
		Report:   &ReportStores{Log: log, Quality: fakeQuality{q}, Label: "美股", Currency: "USD", ExpectedDataType: 1},
	}
	j, err := New(st, clockwork.NewFakeClockAt(time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	j, err = WithMarket(j, usMarket)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func okCells() []coverage.Cell {
	return []coverage.Cell{
		{Dataset: "obs.price_bar", Day: reportDay, Keys: 4, OK: 4},
		{Dataset: "obs.option_open", Day: reportDay, Keys: 2, OK: 2},
		{Dataset: "jp.price_bar", Day: reportDay, Keys: 3, Missing: 3},
	}
}

func TestDailyReportOncePerMarketAlsoWhenClean(t *testing.T) {
	t.Parallel()
	// covers: A1
	ann := &fakeAnn{}
	j := reportJob(t, okCells(), cleanQuality(), nil, ann, &memLog{})
	for range 2 { // the second run is a rerun of the same day: still one message
		if r := j.Run(context.Background(), reportDay, nil); r.Err != nil {
			t.Fatalf("Run: %v", r.Err)
		}
	}
	if len(ann.texts) != 1 {
		t.Fatalf("%d messages, want exactly 1: %q", len(ann.texts), ann.texts)
	}
	text := ann.texts[0]
	for _, want := range []string{"数据日报", "美股", string(reportDay), "无异常"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "条新发现") {
		t.Errorf("the new-findings message is still sent:\n%s", text)
	}
}

var _ = errors.New

func TestDailyReportSections(t *testing.T) {
	t.Parallel()
	// covers: A2
	cells := []coverage.Cell{
		{Dataset: "obs.price_bar", Day: reportDay, Keys: 4, OK: 4},
		{Dataset: "obs.option_open", Day: reportDay, Keys: 5, OK: 2, Missing: 3},
	}
	q := cleanQuality()
	q[0].BidAskMissing, q[0].PriceMissing = 8, 0 // 8 of 100: 8%, under the threshold
	q[1].Rows, q[1].BidAskMissing = 200, 30      // 15%
	probe := openGapProbe{quietProbe{}, []finding.OpenGap{{JobID: "option_open", Dataset: "obs.option_open", Day: reportDay, Reason: "x"},
		{JobID: "bars_refresh_jp", Dataset: "jp.price_bar", Day: reportDay, Reason: "y"}}}
	ann := &fakeAnn{}
	j := reportJob(t, cells, q, probe, ann, &memLog{})
	if r := j.Run(context.Background(), reportDay, nil); r.Err != nil {
		t.Fatal(r.Err)
	}
	text := ann.texts[0]
	for _, want := range []string{
		"采集任务", "obs.price_bar 成功", "obs.option_open 失败",
		"bid/ask 缺失", "股价缺失", "option_open 8%", "quote_snapshot 15%",
		"未关缺口", "obs.option_open",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "jp.price_bar") {
		t.Errorf("a gap of the other market is listed:\n%s", text)
	}
}

// openGapProbe gives the open gaps of a test.
type openGapProbe struct {
	quietProbe
	gaps []finding.OpenGap
}

func (g openGapProbe) OpenGaps(context.Context) ([]finding.OpenGap, error) { return g.gaps, nil }

func TestDailyReportAnomalyRules(t *testing.T) {
	t.Parallel()
	// covers: A3
	q := []DatasetQuality{
		{Dataset: "quote_snapshot", Rows: 600, Instruments: 20, IdenticalInstruments: 12,
			Batches: []BatchQuality{{Batch: "b-ok", Rows: 300, Stale: 10}, {Batch: "b-old", Rows: 300, Stale: 200}}},
		{Dataset: "option_open", Rows: 100, Instruments: 4, IdenticalInstruments: 4, LateRows: 7,
			Batches: []BatchQuality{{Batch: "b3", Rows: 100}}},
	}
	ann := &fakeAnn{}
	j := reportJob(t, okCells(), q, nil, ann, &memLog{})
	if r := j.Run(context.Background(), reportDay, nil); r.Err != nil {
		t.Fatal(r.Err)
	}
	text := ann.texts[0]
	for _, want := range []string{
		"quote_snapshot 多时点报价相同 12/20",
		"quote_snapshot 整批退回旧数据 1 批（200/300）",
		"option_open 补跑超出窗口 7 行",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	// option_open has only 4 instruments: below the minimum of 5, its identical quotes are not an anomaly.
	if strings.Contains(text, "option_open 多时点") {
		t.Errorf("identical quotes of 4 instruments reported:\n%s", text)
	}
	if strings.Contains(text, "无异常") {
		t.Errorf("anomalies present but the report says none:\n%s", text)
	}
}

type flakyAnn struct {
	fails int
	texts []string
}

func (a *flakyAnn) Announce(_ context.Context, text string) error {
	if a.fails > 0 {
		a.fails--
		return errors.New("telegram down")
	}
	a.texts = append(a.texts, text)
	return nil
}

func TestDailyReportFailedSendIsNotRecordedAsSentAndRetried(t *testing.T) {
	t.Parallel()
	// covers: A4
	ann, log := &flakyAnn{fails: 1}, &memLog{}
	j := reportJob(t, okCells(), cleanQuality(), nil, ann, log)
	r := j.Run(context.Background(), reportDay, nil)
	if r.Err == nil {
		t.Fatal("a failed send must fail the run so that it is retried")
	}
	rec, ok, _ := log.Get(context.Background(), "data_check", reportDay)
	if !ok || rec.Sent || rec.Reason != "send_failed" || rec.BuiltAt.IsZero() {
		t.Fatalf("record after a failed send = %+v (found %v), want unsent with reason send_failed and a build time", rec, ok)
	}
	if strings.Contains(rec.Reason, "telegram") {
		t.Fatalf("the reason holds the error text: %q", rec.Reason)
	}
	if r := j.Run(context.Background(), reportDay, nil); r.Err != nil {
		t.Fatalf("retry: %v", r.Err)
	}
	rec, _, _ = log.Get(context.Background(), "data_check", reportDay)
	if !rec.Sent || rec.Reason != "" || len(ann.texts) != 1 {
		t.Fatalf("after the retry: record %+v, %d messages, want sent, no reason, 1 message", rec, len(ann.texts))
	}
}
