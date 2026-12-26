package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/jobs/optionledger"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/jobs/statementcapture"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/flexsection"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The world of the ledger's account tests: the real account_capture, position_marks, statement_capture and
// option_ledger jobs behind the real backfiller and reconciler, over account, mark, section and Flex stores that
// outlive a restart, and counters of what the gateway and Flex are asked. "mine" has a gateway; "daughter" and "wife"
// have statements only.

const (
	adHoliday = contracts.Day("2026-12-25")
	adDataset = "account.capture"
	adMarks   = "account.position_mark"
	adTrades  = "optionledger.flex_trade_row"
)

var adStatementAliases = []string{"daughter", "mine", "wife"}

// adStore is the account store, the mark store and the observation view of account.capture.
type adStore struct {
	observation.Store
	observation.Ledger

	mu        sync.Mutex
	captures  map[string]store.Capture
	marks     []mark.PositionMark
	positions map[string][]store.Position // alias|day
}

func (s *adStore) WriteCapture(_ context.Context, c store.Capture) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.captures[c.ID]; ok {
		return nil
	}
	s.captures[c.ID] = c
	for _, p := range c.Positions {
		p.CaptureID, p.Alias, p.CapturedAt, p.SessionDay = c.ID, c.Alias, c.At, c.SessionDay
		s.positions[c.Alias+"|"+c.SessionDay] = append(s.positions[c.Alias+"|"+c.SessionDay], p)
	}
	return nil
}

func (s *adStore) WriteExecutions(context.Context, string, []store.Execution) error { return nil }

func (s *adStore) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.positions[alias+"|"+day]), nil
}

func (s *adStore) Values(_ context.Context, alias, day string) ([]store.AccountValue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.AccountValue
	for _, c := range s.captures {
		if c.Alias == alias && c.SessionDay == day {
			out = append(out, c.Values...)
		}
	}
	return out, nil
}

func (s *adStore) Executions(context.Context, string, string, string) ([]store.Execution, error) {
	return nil, nil
}

func (s *adStore) WriteMarks(_ context.Context, rows []mark.PositionMark) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.marks = append(s.marks, rows...)
	return nil
}

func (s *adStore) Marks(_ context.Context, alias, day string) ([]mark.PositionMark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []mark.PositionMark
	for _, m := range s.marks {
		if m.Alias == alias && m.SessionDay == day {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *adStore) View(_ context.Context, dataset, subject string, from, to completeness.ObservationDay,
) ([]completeness.Stored, error) {
	if dataset != adDataset {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []completeness.Stored
	for _, c := range s.captures {
		d := completeness.ObservationDay(c.SessionDay)
		for _, subj := range []string{"daily", c.Alias} {
			if d >= from && d <= to && (subject == "" || subject == subj) {
				out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: subj, Day: d},
					Status: completeness.StatusOK, Value: "present"})
			}
		}
	}
	return out, nil
}

// capture stores a capture of one stock position for alias on day.
func (s *adStore) capture(t *testing.T, alias string, day contracts.Day, run string, positions int) {
	t.Helper()
	c := store.Capture{ID: alias + ":" + string(day) + ":" + run, Alias: alias, SessionDay: string(day), Status: "ok",
		Values: []store.AccountValue{{Tag: "NetLiquidation", Value: "1", Currency: "USD"}}}
	for i := range positions {
		c.Positions = append(c.Positions, store.Position{Symbol: "XYZ", SecType: "stock", Exchange: "SMART",
			Currency: "USD", Multiplier: "1", ConID: int64(i + 1), Quantity: "1", AvgCost: "1"})
	}
	if err := s.WriteCapture(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

// adGateway is the account gateway and the market-data gateway.
type adGateway struct {
	broker.Broker
	clk  clockwork.Clock
	mu   sync.Mutex
	down bool
	// reads are the times the account was asked, quotes the number of snapshots.
	reads  []time.Time
	quotes int
}

func (g *adGateway) Account(context.Context) (broker.Account, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reads = append(g.reads, g.clk.Now())
	if g.down {
		return broker.Account{}, errors.New("gateway down")
	}
	return broker.Account{ValuesCollected: true, PositionsCollected: true,
		Values: []broker.AccountValue{{Tag: "NetLiquidation", Value: "1", Currency: "USD"}},
		Positions: []broker.Position{{Quantity: "1", AvgCost: "1",
			Contract: broker.Contract{SecType: "STK", Symbol: "XYZ", Currency: "USD", ConID: 1}}}}, nil
}

func (g *adGateway) Executions(context.Context) (broker.Executions, error) {
	return broker.Executions{}, nil
}

func (g *adGateway) Snapshot(_ context.Context, _ broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.quotes++
	price := 10.0
	out := make([]broker.Quote, len(cs))
	for i := range out {
		out[i] = broker.Quote{Status: broker.StatusOK, Bid: &price, Ask: &price, Last: &price, Close: &price}
	}
	return out, nil
}

func (g *adGateway) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.Exchange = "TSEJ"
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (g *adGateway) Close() error { return nil }

func (g *adGateway) asked() []time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.reads)
}

// adSections are the statement sections option_ledger stored.
type adSections struct {
	mu   sync.Mutex
	rows map[string][]flexsection.Row // alias|section
}

func (s *adSections) Rows(_ context.Context, alias, section string) ([]flexsection.Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rows[alias+"|"+section]), nil
}

func (s *adSections) Statuses(_ context.Context, alias string) ([]flexsection.Status, error) {
	var out []flexsection.Status
	for _, n := range []string{"OpenPosition", "EquitySummaryByReportDateInBase", "ChangeInNAV"} {
		out = append(out, flexsection.Status{Alias: alias, Section: n, State: "present"})
	}
	return out, nil
}

// statement stores the statement of alias for day.
func (s *adSections) statement(alias string, day contracts.Day) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := strings.ReplaceAll(string(day), "-", "")
	add := func(section, key string, a map[string]string) {
		text, _ := json.Marshal(a)
		s.rows[alias+"|"+section] = append(s.rows[alias+"|"+section],
			flexsection.Row{Alias: alias, Section: section, RowKey: key, Attributes: string(text)})
	}
	add("OpenPosition", d+"|SUMMARY|1", map[string]string{"reportDate": d, "levelOfDetail": "SUMMARY", "conid": "1",
		"assetCategory": "STK", "symbol": "XYZ", "currency": "USD", "position": "100", "costBasisPrice": "50",
		"markPrice": "52"})
	add("EquitySummaryByReportDateInBase", d, map[string]string{"reportDate": d, "total": "100", "cash": "10"})
	add("ChangeInNAV", d, map[string]string{"fromDate": d, "toDate": d, "currency": "USD"})
}

// adFlex is Flex: it answers every window, or says the statement is not ready.
type adFlex struct {
	clk      clockwork.Clock
	mu       sync.Mutex
	notReady bool
	fetches  []time.Time
	// stores is called with the window of a fetch that answers: option_ledger stores the sections of it.
	stores func(first, last contracts.Day)
	// block, when set, holds every fetch until it is closed; entered then tells that one waits.
	block, entered chan struct{}
}

func (f *adFlex) Fetch(_ context.Context, req sources.FlexRequest) (sources.FlexReport, error) {
	f.mu.Lock()
	block, entered := f.block, f.entered
	f.mu.Unlock()
	if block != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetches = append(f.fetches, f.clk.Now())
	if f.notReady {
		return sources.FlexReport{}, errors.New("flex: flex_error code=1003")
	}
	if f.stores != nil {
		f.stores(req.First, req.Last)
	}
	return sources.FlexReport{}, nil
}

// answer makes Flex ready or not.
func (f *adFlex) answer(ready bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notReady = !ready
}

func (f *adFlex) asked() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.fetches)
}

// flexStores makes a fetch of Flex store the statement of 12-24 of every alias when its window holds that day, as
// option_ledger stores the sections of a report.
func (w *adWorld) flexStores() {
	w.flex.stores = func(first, last contracts.Day) {
		const day = contracts.Day("2026-12-24")
		if first > day || last < day {
			return
		}
		for _, a := range adStatementAliases {
			w.sections.statement(a, day)
		}
	}
}

// adTradeStore is the option ledger store: the records of the fetches.
type adTradeStore struct {
	store.OptionLedgerReader
	store.OptionLedgerWriter
	mu      sync.Mutex
	records []store.FlexFetchRecord
}

func (s *adTradeStore) RecordFlexFetch(_ context.Context, rec store.FlexFetchRecord, _ []store.FlexTradeRow,
) (store.FlexInsert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, rec)
	return store.FlexInsert{}, nil
}

func (s *adTradeStore) LatestOkFetch(_ context.Context, login, query string) (store.FlexFetchRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out store.FlexFetchRecord
	found := false
	for _, r := range s.records {
		if r.Login == login && r.QueryID == query && r.Status == "ok" {
			out, found = r, true
		}
	}
	return out, found, nil
}

func (s *adTradeStore) StoredAliases(context.Context) ([]string, error) { return []string{}, nil }

type adWorld struct {
	clk      *clockwork.FakeClock
	items    *wlItems
	data     *adStore
	gateway  *adGateway
	sections *adSections
	flex     *adFlex
	trades   *adTradeStore
	queue    *fwQueue
	ledger   swLedger
	cal      clock.Calendar
	log      *lockedBuffer
	// tokyo adds the Tokyo instance of position_marks.
	tokyo bool
	// only limits the jobs of the processes; nil: all four.
	only []string
	// make builds the jobs of the processes in place of the account jobs, when set.
	make func(t *testing.T) []contracts.Job
	// noLedger runs the processes as before the work ledger.
	noLedger bool
	// old wraps the run ledger and reads the gaps, when set.
	old *oldJudge

	host *consoleHost
	rec  runner.Reconciler
}

// newAD is a world at now with empty stores; 12-25 has no session. No process runs yet: boot does.
func newAD(now time.Time) *adWorld {
	clk := clockwork.NewFakeClockAt(now)
	return &adWorld{clk: clk, items: &wlItems{items: map[workitem.Key]workitem.Item{}},
		data:    &adStore{captures: map[string]store.Capture{}, positions: map[string][]store.Position{}},
		gateway: &adGateway{clk: clk}, sections: &adSections{rows: map[string][]flexsection.Row{}},
		flex: &adFlex{clk: clk}, trades: &adTradeStore{}, queue: &fwQueue{cgPoster{clk: clk}},
		ledger: swLedger{newOpsMem(contracts.Day(now.Format(time.DateOnly)))},
		cal:    wlHolidays{holiday: adHoliday}, log: &lockedBuffer{}}
}

func (w *adWorld) jobs(t *testing.T) []contracts.Job {
	t.Helper()
	if w.make != nil {
		return w.make(t)
	}
	cal := jobshared.UnionCalendar(w.cal)
	account, err := accountcapture.New(accountcapture.Config{Main: "mine",
		Readers: map[string]broker.AccountReader{"mine": w.gateway}, Writer: w.data, Clock: w.clk})
	if err != nil {
		t.Fatal(err)
	}
	marks, err := positionmarks.New(w.gateway, []string{"mine"}, w.data, w.data, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	us, ok := marketOfInstance("position_marks", "position_marks")
	if !ok {
		t.Fatal("no US market of position_marks")
	}
	if marks, err = positionmarks.WithMarket(marks, us); err != nil {
		t.Fatal(err)
	}
	statements, err := statementcapture.New(statementcapture.Config{Aliases: adStatementAliases, Gateway: []string{"mine"},
		Existing: w.data, Sections: w.sections, Account: w.data, Marks: w.data, Calendar: cal, Clock: w.clk})
	if err != nil {
		t.Fatal(err)
	}
	trades, err := optionledger.New(optionledger.OptionLedgerStores{Ledger: w.trades, Read: w.trades},
		optionledger.OptionLedgerConfig{HistoryFrom: "2026-12-01",
			Accounts: map[string]string{"U1": "mine", "U2": "daughter", "U3": "wife"},
			Logins:   []optionledger.FlexRun{{Name: "home", QueryIDs: []string{"1"}, Required: true, Source: w.flex}}},
		w.clk)
	if err != nil {
		t.Fatal(err)
	}
	all := []contracts.Job{trades, statements, account, marks}
	if w.tokyo {
		all = append(all, w.tokyoMarks(t))
	}
	return slices.DeleteFunc(all, func(j contracts.Job) bool { return w.only != nil && !slices.Contains(w.only, j.ID()) })
}

// start runs a new process over the stores of the world.
func (w *adWorld) start(t *testing.T) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(w.log, nil))
	cal := jobshared.UnionCalendar(w.cal)
	var ops store.OpsLedger = w.ledger
	if w.old != nil {
		w.old.OpsLedger = w.ledger
		ops = w.old
	}
	w.host = newConsoleHost(w.queue, &jcLog{}, ops, w.clk, log, w.queue, nil)
	a := &app{log: log, getenv: func(string) string { return "" }, deps: deps{ext: map[string]any{
		extWorkLedger: workLedgerDeps{
			openSource: func(context.Context, *app, string) (observationSource, func()) {
				if w.noLedger {
					return nil, func() {}
				}
				return w.data, func() {}
			},
			openWork: func(context.Context, string) (workitem.Store, error) { return w.items, nil },
		},
	}}}
	wrap, stop := startWorkLedger(t.Context(), a, w.host, cal, "dsn")
	t.Cleanup(stop)
	current := wrap(w.jobs(t))
	rec, bf := reconcile.NewReconciler(ops, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	if w.old != nil {
		reconcile.WithGapReader(rec, w.old)
		reconcile.WithGapReader(bf, w.old)
	}
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.rec = rec
}

func (w *adWorld) turn(t *testing.T) {
	t.Helper()
	for range 40 {
		if _, err := w.host.ConsoleTurn(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
}

// claimWhileFlexIsSlow runs the queue as the ticker does, each claim in a goroutine of its own: the first run waits in
// Flex while the queue is claimed further, then Flex answers and the queue is run to its end.
func (w *adWorld) claimWhileFlexIsSlow(t *testing.T) {
	t.Helper()
	block, entered := make(chan struct{}), make(chan struct{}, 1)
	w.flex.mu.Lock()
	w.flex.block, w.flex.entered = block, entered
	w.flex.mu.Unlock()
	claim := func() []runner.ConsoleRun {
		runs, err := w.host.ClaimConsole(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return runs
	}
	var first []runner.ConsoleRun
	for range 3 { // a pass that queues claims nothing
		if first = claim(); len(first) > 0 {
			break
		}
	}
	if len(first) == 0 {
		t.Fatal("nothing to claim")
	}
	var wg sync.WaitGroup
	wg.Go(func() { first[0](t.Context()) })
	<-entered
	for range 10 {
		for _, run := range claim() {
			run(t.Context())
		}
	}
	close(block)
	wg.Wait()
	w.turn(t)
}

// check is the check of the day the scheduler makes, and the console turns.
func (w *adWorld) check(t *testing.T) {
	t.Helper()
	if err := w.rec.Reconcile(t.Context(), contracts.Day(w.clk.Now().UTC().Format(time.DateOnly))); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
}

// boot is a start followed by the check.
func (w *adWorld) boot(t *testing.T) {
	t.Helper()
	w.start(t)
	w.check(t)
}

// hours advances the clock hour by hour, with the console turns after each.
func (w *adWorld) hours(t *testing.T, n int) {
	t.Helper()
	for range n {
		w.clk.Advance(time.Hour)
		w.turn(t)
	}
}

func (w *adWorld) item(dataset, subject string, day contracts.Day) workitem.Item {
	return w.items.of(dataset, subject, day)
}

func (w *adWorld) states(dataset string, day contracts.Day, subjects ...string) string {
	var out []string
	for _, s := range subjects {
		out = append(out, fmt.Sprintf("%s=%s", s, w.item(dataset, s, day).State))
	}
	return strings.Join(out, " ")
}

// tokyoMarks is position_marks_jp.
func (w *adWorld) tokyoMarks(t *testing.T) contracts.Job {
	t.Helper()
	j, err := positionmarks.New(w.gateway, []string{"mine"}, w.data, w.data, w.clk)
	if err != nil {
		t.Fatal(err)
	}
	jp, ok := marketOfInstance("position_marks", "position_marks_jp")
	if !ok {
		t.Fatal("no Tokyo market of position_marks")
	}
	if j, err = positionmarks.WithMarket(j, jp); err != nil {
		t.Fatal(err)
	}
	return j
}

// adTokyo is the calendar of the world with the Tokyo close at 06:30 UTC.
type adTokyo struct{ wlHolidays }

func (c adTokyo) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.fwCalendar.Session(ctx, id, day)
	if id != "XTKS" {
		return c.wlHolidays.Session(ctx, id, day)
	}
	if s.IsSession {
		s.OpenAt, s.CloseAt = s.OpenAt.Add(-14*time.Hour), s.CloseAt.Add(-14*time.Hour-30*time.Minute)
	}
	return s, err
}
