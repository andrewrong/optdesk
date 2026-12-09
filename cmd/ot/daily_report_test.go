package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

// emptyProbe finds nothing in any table.
type emptyProbe struct{}

func (emptyProbe) RepeatedReadings(context.Context, []string, contracts.Day, contracts.Day) ([]finding.ReadingRepeat, error) {
	return nil, nil
}
func (emptyProbe) LateOpenQuotes(context.Context, contracts.Day, contracts.Day) ([]finding.LateQuotes, error) {
	return nil, nil
}
func (emptyProbe) NewestCandidateRuns(context.Context, contracts.Day, contracts.Day) ([]finding.CandidateRun, error) {
	return nil, nil
}
func (emptyProbe) SettingsChangedAt(context.Context) (time.Time, bool, error) {
	return time.Time{}, false, nil
}
func (emptyProbe) OpenGaps(context.Context) ([]finding.OpenGap, error) { return nil, nil }
func (emptyProbe) EarningsChecks(context.Context, contracts.Day, contracts.Day) ([]finding.EarningsCheck, error) {
	return nil, nil
}
func (emptyProbe) BarShapes(context.Context, contracts.Day, contracts.Day) ([]finding.BarShape, error) {
	return nil, nil
}
func (emptyProbe) VolDivergences(context.Context, contracts.Day, contracts.Day) ([]finding.VolDivergence, error) {
	return nil, nil
}
func (emptyProbe) Close() error { return nil }

type memFindingWriter struct{ finding.Writer }

func (memFindingWriter) InsertRun(_ context.Context, r finding.Run) (finding.Run, error) {
	r.RunID = 1
	return r, nil
}
func (memFindingWriter) MarkNoticed(context.Context, int64) error { return nil }
func (memFindingWriter) Close() error                             { return nil }

type noQuality struct{}

func (noQuality) Quality(context.Context, datacheck.QualityQuery) ([]datacheck.DatasetQuality, error) {
	return []datacheck.DatasetQuality{{Dataset: "option_open", Rows: 10, Instruments: 2}}, nil
}

// flakySender fails the first fails sends and records the others.
type flakySender struct {
	mu    sync.Mutex
	fails int
	texts []string
}

func (s *flakySender) Send(_ context.Context, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fails > 0 {
		s.fails--
		return errors.New("secret-token-in-error")
	}
	s.texts = append(s.texts, text)
	return nil
}

var _ notify.Sender = (*flakySender)(nil)

// reportOpeners are the openers of the real job over fakes; the datacheck constructor and WithMarket are the real ones.
func reportOpeners(s notify.Sender, log datacheck.ReportLog, got *datacheck.Stores) dataCheckOpeners {
	return dataCheckOpeners{
		writer: func(context.Context, string) (finding.Writer, error) { return memFindingWriter{}, nil },
		probe:  func(context.Context, string) (finding.Probe, error) { return emptyProbe{}, nil },
		cov:    func(context.Context, string) (coverage.Reader, error) { return fakeCoverage{}, nil },
		sender: func() (notify.Sender, error) { return s, nil },
		mk: func(st datacheck.Stores, c clock.Clock) (contracts.Job, error) {
			if got != nil {
				*got = st
			}
			return datacheck.New(st, c)
		},
		quality:   func(context.Context, string) (datacheck.QualityReader, error) { return noQuality{}, nil },
		reportLog: func() datacheck.ReportLog { return log },
	}
}

func buildReportJob(t *testing.T, market int, o dataCheckOpeners) (contracts.Job, error) {
	t.Helper()
	f := jobFactory{clk: clockwork.NewFakeClockAt(time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC))}
	f.d.withDataCheckMarket = datacheck.WithMarket
	f.market = marketsOf(jobDataCheck)[market]
	jc := &jobCtx{cfg: runOnceConfig{dataCheckDSN: "dc"}, extra: &closerSet{}}
	return f.dataCheck(t.Context(), jc, o)
}

func TestDailyReportWiredPerMarket(t *testing.T) {
	t.Parallel()
	// covers: A6
	markets := marketsOf(jobDataCheck)
	if len(markets) < 2 {
		t.Fatalf("%d markets", len(markets))
	}
	labels := map[string]bool{}
	for i, m := range markets {
		var st datacheck.Stores
		if _, err := buildReportJob(t, i, reportOpeners(&flakySender{}, newFileReportLog(filepath.Join(t.TempDir(), "r.json")), &st)); err != nil {
			t.Fatalf("%s: %v", m.ID, err)
		}
		r := st.Report
		if r == nil || r.Log == nil || r.Quality == nil || r.Label == "" || r.Currency == "" || r.ExpectedDataType == 0 {
			t.Fatalf("%s: report stores %+v", m.ID, r)
		}
		labels[r.Label] = true
	}
	if len(labels) != len(markets) {
		t.Fatalf("the markets share a label: %v", labels)
	}
}

func TestDailyReportSendFailureRetried(t *testing.T) {
	t.Parallel()
	// covers: A4
	log := newFileReportLog(filepath.Join(t.TempDir(), "r.json"))
	s := &flakySender{fails: 1}
	j, err := buildReportJob(t, 0, reportOpeners(s, log, nil))
	if err != nil {
		t.Fatal(err)
	}
	if r := j.Run(t.Context(), "2026-11-25", nil); r.Err == nil {
		t.Fatal("a failed send must fail the run")
	}
	recs, _ := log.All()
	if len(recs) != 1 || recs[0].Sent || recs[0].Reason == "" || strings.Contains(recs[0].Reason, "secret") {
		t.Fatalf("records after the failure: %+v", recs)
	}
	if r := j.Run(t.Context(), "2026-11-25", nil); r.Err != nil {
		t.Fatalf("retry: %v", r.Err)
	}
	recs, _ = log.All()
	if len(s.texts) != 1 || len(recs) != 1 || !recs[0].Sent {
		t.Fatalf("after the retry: %d texts, records %+v", len(s.texts), recs)
	}
}

func TestDailyReportUndeliveredIsVisible(t *testing.T) {
	t.Parallel()
	// covers: A5
	built := time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC)
	recs := []datacheck.ReportRecord{
		{Market: "data_check", Day: "2026-11-25", BuiltAt: built, Reason: "send_failed"},
		{Market: "data_check_jp", Day: "2026-11-25", BuiltAt: built, Sent: true},
	}
	lines := strings.Join(datacheck.ReportStatusLines(recs), "\n")
	for _, want := range []string{"data_check", "2026-11-25", "未发出", "send_failed", "已发出"} {
		if !strings.Contains(lines, want) {
			t.Errorf("status lacks %q:\n%s", want, lines)
		}
	}
	if got := datacheck.ReportMorningLine(recs, built.Add(119*time.Minute)); got != "" {
		t.Errorf("named before 2 hours: %q", got)
	}
	got := datacheck.ReportMorningLine(recs, built.Add(121*time.Minute))
	if !strings.Contains(got, "data_check") || !strings.Contains(got, "2026-11-25") || !strings.Contains(got, "send_failed") {
		t.Errorf("morning line %q does not name the unsent report", got)
	}
	if strings.Contains(got, "data_check_jp") {
		t.Errorf("a sent report is named: %q", got)
	}
	// the morning sender adds the line after the report text and leaves the text itself as it was
	log := newFileReportLog(filepath.Join(t.TempDir(), "r.json"))
	_ = log.Put(t.Context(), recs[0])
	inner := &flakySender{}
	m := morningSender{inner: inner, log: log, now: func() time.Time { return built.Add(10 * time.Hour) }}
	if err := m.Send(t.Context(), "早报正文"); err != nil {
		t.Fatal(err)
	}
	if len(inner.texts) != 1 || !strings.HasPrefix(inner.texts[0], "早报正文") || !strings.Contains(inner.texts[0], "2026-11-25") {
		t.Errorf("morning text %q", inner.texts)
	}
}

func TestDailyReportUndeliveredIsVisibleOnDataHealthPage(t *testing.T) {
	t.Parallel()
	// covers: A5
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	built := time.Date(2026, 11, 13, 19, 0, 0, 0, time.UTC)
	log := reportLogOf(a)
	for _, r := range []datacheck.ReportRecord{
		{Market: "data_check", Day: "2026-11-13", BuiltAt: built, Reason: "send_failed"},
		{Market: "data_check_jp", Day: "2026-11-13", BuiltAt: built, Sent: true},
	} {
		if err := log.Put(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	rd := siteReaders{ext: map[string]any{siteDataHealthChecksKey: finding.Reader(fakeFindingReader{})}}
	code, body := dataHealthGet(t, a, rd)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	validateDataHealth(t, body)
	for _, want := range []string{"未发出", "send_failed", "已发出", "2026-11-13"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("page lacks %q: %s", want, body)
		}
	}
}
