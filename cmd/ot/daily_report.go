package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/datacheck"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store/findingpg"
)

// Design: R-optdesk-189. The daily report of each market is built and sent by the data_check instance of the market;
// the state of each report (built, sent, why not) is kept in a small file under $OT_HOME/state, so that the
// scheduler writes it and the page process reads it.

// reportMarket is the per-market config of the daily report: the currency of its quote rows and
// the market_data_type its capture batches should carry (1 live, 2 frozen, 3 delayed).
type reportMarket struct {
	currency     string
	expectedType int
}

// reportMarkets is by calendar.
var reportMarkets = map[string]reportMarket{
	instrumentclass.CalendarUS: {"USD", 1},
	instrumentclass.CalendarJP: {"JPY", 1},
}

// reportLogFile is the file of the report states under the state directory of $OT_HOME.
const reportLogFile = "daily_report.json"

// fileReportLog keeps the report records in one JSON file, replaced atomically on every Put.
type fileReportLog struct {
	path string
	mu   sync.Mutex
}

var _ datacheck.ReportLog = (*fileReportLog)(nil)

func newFileReportLog(path string) *fileReportLog { return &fileReportLog{path: path} }

func reportKey(market string, day contracts.Day) string { return market + "/" + string(day) }

func (l *fileReportLog) load() (map[string]datacheck.ReportRecord, error) {
	b, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]datacheck.ReportRecord{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read report log: %w", err)
	}
	m := map[string]datacheck.ReportRecord{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("parse report log: %w", err)
	}
	return m, nil
}

// Get returns the record of (market, day); false when there is none.
func (l *fileReportLog) Get(_ context.Context, market string, day contracts.Day) (datacheck.ReportRecord, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, err := l.load()
	if err != nil {
		return datacheck.ReportRecord{}, false, err
	}
	r, ok := m[reportKey(market, day)]
	return r, ok, nil
}

// Put stores r in place of the record of its market and day.
func (l *fileReportLog) Put(_ context.Context, r datacheck.ReportRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, err := l.load()
	if err != nil {
		return err
	}
	m[reportKey(r.Market, r.Day)] = r
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode report log: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return fmt.Errorf("make report log directory: %w", err)
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return fmt.Errorf("write report log: %w", err)
	}
	if err := os.Rename(tmp, l.path); err != nil {
		return fmt.Errorf("replace report log: %w", err)
	}
	return nil
}

// All returns every record, ascending by market then day.
func (l *fileReportLog) All() ([]datacheck.ReportRecord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, err := l.load()
	if err != nil {
		return nil, err
	}
	out := make([]datacheck.ReportRecord, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Market != out[j].Market {
			return out[i].Market < out[j].Market
		}
		return out[i].Day < out[j].Day
	})
	return out, nil
}

// morningSender adds reportMorningLine to the text of the morning report.
type morningSender struct {
	inner notify.Sender
	log   *fileReportLog
	now   func() time.Time
}

func (m morningSender) Send(ctx context.Context, text string) error {
	if recs, err := m.log.All(); err == nil {
		if line := datacheck.ReportMorningLine(recs, m.now()); line != "" {
			text += "\n" + line
		}
	}
	return m.inner.Send(ctx, text)
}

// reportLogOf is the file of the report states of this installation.
func reportLogOf(a *app) *fileReportLog {
	return newFileReportLog(filepath.Join(a.getenv("OT_HOME"), "state", reportLogFile))
}

// pgQuality adapts the quality reader of findingpg to the data check.
type pgQuality struct{ r *findingpg.QualityReader }

func (p pgQuality) Close() error { return p.r.Close() }

func (p pgQuality) Quality(ctx context.Context, q datacheck.QualityQuery) ([]datacheck.DatasetQuality, error) {
	rows, err := p.r.Quality(ctx, q.Day, q.Currency, q.ExpectedDataType, q.OldQuoteMinutes)
	if err != nil {
		return nil, err
	}
	out := make([]datacheck.DatasetQuality, 0, len(rows))
	for _, r := range rows {
		d := datacheck.DatasetQuality{Dataset: r.Dataset, Rows: r.Rows, BidAskMissing: r.BidAskMissing, PriceMissing: r.PriceMissing,
			Instruments: r.Instruments, IdenticalInstruments: r.IdenticalInstruments, LateRows: r.LateRows, OldRows: r.OldRows}
		for _, b := range r.Batches {
			d.Batches = append(d.Batches, datacheck.BatchQuality{Batch: b.Batch, Rows: b.Rows, Stale: b.Stale})
		}
		out = append(out, d)
	}
	return out, nil
}

// openReportQuality opens the quality reader with the data check line.
func openReportQuality(ctx context.Context, dsn string) (datacheck.QualityReader, error) {
	r, err := findingpg.OpenQuality(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return pgQuality{r}, nil
}

// reportLinesOf reads the report states for the data health page; an unreadable file gives no lines, the page is
// then as it was.
func reportLinesOf(a *app) []string {
	recs, err := reportLogOf(a).All()
	if err != nil {
		return nil
	}
	return datacheck.ReportStatusLines(recs)
}
