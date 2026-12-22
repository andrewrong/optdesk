package optionopen

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	// The zone database is embedded so that a zone name loads on every machine.
	_ "time/tzdata"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/pelletier/go-toml/v2"
)

//go:embed job_pull.toml
var pullManifest []byte

// PullDatasetID is the dataset id of the keys of the US pull: the stored table the pull writes.
const PullDatasetID = "obs.option_open"

// PlanReader is the read side of openquote.OptionOpenPlanStore: the pull never writes a plan.
type PlanReader interface {
	Plan(ctx context.Context, day contracts.Day, slot string, underlyingIDs ...int64) ([]contracts.OptionOpenItem, error)
}

// ContractLister is the read side of openquote.OptionContractStore.
type ContractLister interface {
	ListOptions(ctx context.Context, underlyingID int64) ([]openquote.OptionRef, error)
}

// PullDeps are the ports of the pull job. Log may be nil.
type PullDeps struct {
	Broker    broker.Broker
	Plans     PlanReader
	Contracts ContractLister
	Writer    openquote.OptionOpenWriter
	// Reader reads the rows stored for a batch; optional: the Writer is used when it also reads.
	Reader      openquote.OptionOpenSlotReader
	Instruments store.InstrumentReader
	// Resolver and Options are optional: with both, and a Broker that lists contracts, a contract of the open scope
	// that has no con id is filled by one batch request per (underlying, expiry, class, side).
	Resolver store.InstrumentResolver
	Options  openquote.OptionContractStore
	// Reasons is optional: with it, each round writes a missing_contract row for every expected contract it did not
	// collect, under the scope contract:<osi>.
	Reasons runview.ReasonWriter
	Clock   clock.Clock
	Log     *slog.Logger
	// Pause waits d after a timeout of an open gap relist (the pace of the pre-open listing); nil waits on a timer.
	Pause func(ctx context.Context, d time.Duration) error
}

// NewPullFunc is the constructor of the option_open job (NewPull).
type NewPullFunc func(PullDeps) (contracts.Job, error)

var _ NewPullFunc = NewPull

type pullTable struct {
	Version          int      `toml:"version"`
	ID               string   `toml:"id"`
	Zone             string   `toml:"zone"`
	Currency         string   `toml:"currency"`
	Exchange         string   `toml:"exchange"`
	Slot             string   `toml:"slot"`
	Chunk            int      `toml:"chunk"`
	MaxPerKey        int      `toml:"max_per_key"`
	BudgetMinutes    int      `toml:"budget_minutes"`
	StopAfter        string   `toml:"stop_after"`
	HeartbeatSeconds int      `toml:"heartbeat_seconds"`
	MinOKShare       float64  `toml:"min_ok_share"`
	MissingRateMax   float64  `toml:"missing_rate_max"`
	RetryClasses     []string `toml:"retry_classes"`
	Schedule         struct {
		Calendar         string `toml:"calendar"`
		Anchor           string `toml:"anchor"`
		Offset           string `toml:"offset"`
		RunBound         string `toml:"run_bound"`
		RestartSensitive bool   `toml:"restart_sensitive"`
	} `toml:"schedule"`
}

type pull struct {
	datasetID string // the dataset id of the keys the pull plans
	m         pullTable
	d         PullDeps
	loc       *time.Location
	stop      int // stop_after in minutes after midnight, local
	offset    time.Duration
	runBound  time.Duration
	retry     map[Class]bool
	reader    openquote.OptionOpenSlotReader
}

// NewPull builds the option_open job from the embedded job_pull.toml.
func NewPull(d PullDeps) (contracts.Job, error) {
	if d.Broker == nil || d.Plans == nil || d.Contracts == nil || d.Writer == nil || d.Instruments == nil || d.Clock == nil {
		return nil, errors.New("optionopen: pull: broker, plan store, contract store, writer, instrument reader and clock are required")
	}
	rd := slotReader(d)
	if rd == nil {
		return nil, errors.New("optionopen: pull: neither the reader nor the writer reads the stored rows of a slot")
	}
	var m pullTable
	if err := toml.Unmarshal(pullManifest, &m); err != nil {
		return nil, fmt.Errorf("optionopen: pull manifest: %w", err)
	}
	loc, err := time.LoadLocation(m.Zone)
	if err != nil {
		return nil, errors.New("optionopen: pull manifest: zone is unknown")
	}
	p := &pull{datasetID: PullDatasetID, m: m, d: d, loc: loc, retry: map[Class]bool{}, reader: rd}
	if !m.inRange() {
		return nil, errors.New("optionopen: pull manifest: id, slot, chunk, max_per_key, budget_minutes and min_ok_share are out of range")
	}
	if p.stop, err = hhmm(m.StopAfter); err != nil {
		return nil, errors.New("optionopen: pull manifest: stop_after must be HHMM")
	}
	if p.offset, err = time.ParseDuration(m.Schedule.Offset); err != nil {
		return nil, errors.New("optionopen: pull manifest: schedule.offset is not a duration")
	}
	if p.runBound, err = time.ParseDuration(m.Schedule.RunBound); err != nil {
		return nil, errors.New("optionopen: pull manifest: schedule.run_bound is not a duration")
	}
	for _, c := range m.RetryClasses {
		p.retry[Class(c)] = true
	}
	return p, nil
}

func hhmm(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if len(s) != 4 || err != nil || n/100 > 23 || n%100 > 59 {
		return 0, errors.New("bad time")
	}
	return n/100*60 + n%100, nil
}

// ID is the job id of the manifest.
func (p *pull) ID() string { return p.m.ID }

// Rules is the one declaration of the job's rules: the slot of the manifest, the plan job of the same day that the
// pull reads, the window (the calendar of the schedule and no offsets: the window of the keys opens and closes with
// the session), the run bound, and the restart rule (true when a restart between the slot start and the window
// close must be avoided).
func (p *pull) Rules() runner.JobRules { return p.rulesAfter("option_open_plan") }

func (p *pull) rulesAfter(plan string) runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: p.m.Schedule.Calendar, Anchor: p.m.Schedule.Anchor, Offset: p.offset,
		After: []string{plan}, Window: &runner.WindowRule{CalendarID: p.m.Schedule.Calendar},
		RunBound: p.runBound, RestartSensitive: p.m.Schedule.RestartSensitive}
}

// LiveUntil is stop_after of the day in the zone of the manifest: a key asked for later reads quotes that are not
// those of the open, so the runner ends it unfillable(window_passed) and does not run the job (runner.Live).
func (p *pull) LiveUntil(day, _ string) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, day, p.loc)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day(), p.stop/60, p.stop%60, 0, 0, p.loc), true
}

// errNoPlan is the empty stored plan: Plan returns no key for it, Run is Retryable.
var errNoPlan = errors.New("no plan")

// batch is one key: stocks whose items together are at most max_per_key (a single stock over it is a batch alone).
type batch struct {
	subject string
	items   []contracts.OptionOpenItem
	fresh   bool // a re-capture: every item is asked again, whatever final row is stored
}

// batches reads the plan of the day and cuts it into keys, in the order of the underlying ids.
func (p *pull) batches(ctx context.Context, day contracts.Day) ([]batch, error) {
	items, err := p.d.Plans.Plan(ctx, day, p.m.Slot)
	if err != nil {
		return nil, newErr(contracts.Retryable, "plan: %v", err)
	}
	if len(items) == 0 {
		return nil, errNoPlan
	}
	return p.cutBatches(items), nil
}

// cutBatches cuts the items, ordered by underlying, into batches of at most max_per_key items (a single stock over it
// is a batch alone).
func (p *pull) cutBatches(items []contracts.OptionOpenItem) []batch {
	items = heldUnderlyingsFirst(items)
	var out []batch
	for i := 0; i < len(items); {
		j := i
		for j < len(items) && items[j].UnderlyingID == items[i].UnderlyingID {
			j++
		}
		if n := len(out); n > 0 && len(out[n-1].items)+(j-i) <= p.m.MaxPerKey {
			out[n-1].items = append(out[n-1].items, items[i:j]...)
		} else {
			out = append(out, batch{subject: fmt.Sprintf("batch-%03d", len(out)+1), items: items[i:j:j]})
		}
		i = j
	}
	return out
}

// heldUnderlyingsFirst moves every underlying with at least one held-class item to the front, keeping the order
// inside the held group and inside the rest, so a late cutoff loses stocks without positions first.
func heldUnderlyingsFirst(items []contracts.OptionOpenItem) []contracts.OptionOpenItem {
	held := map[int]bool{}
	for _, it := range items {
		if string(it.Class) == string(ClassHeld) {
			held[it.UnderlyingID] = true
		}
	}
	if len(held) == 0 {
		return items
	}
	out := make([]contracts.OptionOpenItem, 0, len(items))
	for _, want := range []bool{true, false} {
		for _, it := range items {
			if held[it.UnderlyingID] == want {
				out = append(out, it)
			}
		}
	}
	return out
}

// Plan returns one key per batch of the stored plan and a hash of the batches and their plan ids. Before the plan of
// the day is stored it returns no keys and no error, so the pull waits for a later pass; Run of the same day with no
// plan is NoValue.
func (p *pull) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	bs, err := p.batches(ctx, day)
	if errors.Is(err, errNoPlan) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	h := sha256.New()
	keys := make([]contracts.ExpectedKey, len(bs))
	for i, b := range bs {
		keys[i] = contracts.ExpectedKey{DatasetID: p.datasetID, SubjectKey: b.subject}
		fmt.Fprintf(h, "%s|%s|%d\n", b.subject, b.items[0].PlanID, len(b.items))
	}
	return keys, fmt.Sprintf("%x", h.Sum(nil)), nil
}

type typedError struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

func newErr(kind contracts.ErrorKind, format string, a ...any) contracts.TypedError {
	return &typedError{kind: kind, err: fmt.Errorf("option_open: "+format, a...)}
}

// Run quotes the keys of day. The rows of a key are written after each group and the next run asks only the items
// with no final row; a key asked for after stop_after is not run (LiveUntil). At the
// end the postcondition of Decision 22 holds: at least min_ok_share of the planned items that are not deferred
// are ok, else the run is a failed run.
func (p *pull) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	return p.fault(day, keys, p.run(ctx, day, keys))
}

// fault writes the one fault line of a Retryable end through the Log of the job and returns res.
func (p *pull) fault(day contracts.Day, keys []contracts.ExpectedKey, res contracts.JobResult) contracts.JobResult {
	if res.Err != nil && res.Err.Kind() == contracts.Retryable && p.d.Log != nil {
		key := ""
		if len(keys) > 0 {
			key = keys[0].SubjectKey
		}
		p.d.Log.Warn(fmt.Sprintf("fault stage=%s day=%s key=%s reason=%s", p.m.ID, day, key, res.Err.Error()))
	}
	return res
}

// runPlan refuses a day other than the clock's date (the local date of p.loc): the pull reads live quotes, which
// are those of today and never of a past day. Then it reads the plan of day; none is the Retryable "the plan of
// <day> is gone"; a store error is returned as it is.
func (p *pull) runPlan(ctx context.Context, day contracts.Day) ([]batch, contracts.TypedError) {
	if today := contracts.Day(p.d.Clock.Now().In(p.loc).Format(time.DateOnly)); today != day {
		return nil, newErr(contracts.Permanent, "option_open pull of %s refused: it reads live quotes and the date of the clock is %s", day, today)
	}
	bs, err := p.batches(ctx, day)
	if errors.Is(err, errNoPlan) {
		return nil, newErr(contracts.Retryable, "the plan of %s is gone", day)
	}
	if err != nil {
		return nil, asTyped(err, contracts.Retryable)
	}
	return bs, nil
}

func (p *pull) run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	bs, terr := p.runPlan(ctx, day)
	if terr != nil {
		return contracts.JobResult{Err: terr}
	}
	byKey := map[string]batch{}
	for _, b := range bs {
		byKey[b.subject] = b
	}
	var res contracts.JobResult
	planned, ok, unread, partial, outside, noQuote, added, empty := 0, 0, 0, 0, 0, 0, 0, 0
	same := sameRows{partial: true, empty: true}
	expected, collected := 0, 0
	for _, k := range keys {
		b, found := byKey[k.SubjectKey]
		if !found {
			return withErr(res, newErr(contracts.Permanent, "unknown key %q", k.SubjectKey))
		}
		for _, it := range b.items {
			if !it.Deferred {
				planned++
			}
		}
		rows, prior, osi, holes, terr := p.runKeyOsi(ctx, b)
		res.Returned += len(rows)
		if terr != nil {
			return withErr(res, terr)
		}
		now := countOKPartial(rows)
		addedMiss := addedWithoutQuote(b.items, rows)
		warnBand(p.d.Log, holes, addedMiss)
		rows, extra := splitAdded(b.items, rows)
		now.empty = countEmpty(rows)
		same.compare(prior, now)
		empty += now.empty
		added += extra
		outside += outsideBand(rows)
		sc := p.settleKey(ctx, day, k, scopeOf(b.items, rows, osi).withBand(holes, addedMiss, osi))
		expected += sc.expected
		collected += sc.collected
		for _, r := range rows {
			switch {
			case r.Status == stOK:
				ok++
			case r.Status == stPartial:
				partial++
			case isNoQuoteRow(r):
				noQuote++
			case r.Status == stDisconnected, r.Status == stError, r.Status == stDeadline, r.Status == stDeferred && r.ErrorCode != nil && !r.OutsideBand:
				unread++
			}
		}
		res.Usable = ok
	}
	res = postcondition(res, p.m.MinOKShare, planned, ok, unread, partial, outside, noQuote, added, empty, same)
	return p.withScope(res, expected, collected)
}

// withScope makes the counts of a run that ended without an error the expected and the collected contracts, when the
// manifest sets a missing rate: the reconciler judges the missing share from them.
func (p *pull) withScope(res contracts.JobResult, expected, collected int) contracts.JobResult {
	if res.Err == nil && expected > 0 && p.m.MissingRateMax > 0 {
		res.Returned, res.Usable = expected, collected
	}
	return res
}

// MissingRateMax is the largest share of the expected contracts that may be missing for a key to be present
// (manifest missing_rate_max); 0 leaves the rule off.
func (p *pull) MissingRateMax() float64 { return p.m.MissingRateMax }

// underShare is the result of a batch that ended under the ok share: Retryable when rows were not asked (the broker
// answered nothing at the moment), or are partial or empty (no field arrived) and differ from the rows stored before
// the attempt (the same captureID keeps the run idempotent), else Permanent. Rows equal to the stored ones (same ok,
// same partial, same empty) are Permanent: asking the same contracts again gets the same answer.
func underShare(res contracts.JobResult, ok, planned, unread, partial, outside, added, empty int, share float64, same sameRows) contracts.JobResult {
	if unread > 0 {
		return withErr(res, newErr(contracts.Retryable,
			"%d of %d planned items ok, under the share %.2f; ok=%d partial=%d unread=%d outside_band=%d added=%d (not asked: spot unread or broker unavailable)",
			ok, planned, share, ok, partial, unread, outside, added))
	}
	kind, note := contracts.Permanent, ""
	switch {
	case partial > 0 && !same.partial:
		kind, note = contracts.Retryable, " (partial rows are new or changed since the stored ones)"
	case empty > 0 && !same.empty:
		kind, note = contracts.Retryable, " (empty rows are new or changed since the stored ones)"
	case empty > 0:
		note = " (the empty rows did not change between attempts)"
	case partial > 0:
		note = " (the partial rows did not change between attempts)"
	}
	return withErr(res, newErr(kind, "%d of %d planned items ok, under the share %.2f; ok=%d partial=%d planned=%d unread=%d outside_band=%d added=%d%s",
		ok, planned, share, ok, partial, planned, unread, outside, added, note))
}

func withErr(r contracts.JobResult, e contracts.TypedError) contracts.JobResult {
	r.Err = e
	return r
}

func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}

// runKeyOsi quotes the items of one batch that have no final stored row; Core writes the rows as they are built. The
// stored final rows are returned with the new ones, so the postcondition counts the whole batch. On a cancel the rows
// in hand are returned with the error. It also returns the osi of each contract it built, by instrument id.
func (p *pull) runKeyOsi(ctx context.Context, b batch) ([]contracts.OptionOpen, storedCounts, map[int]string, []bandHole, contracts.TypedError) {
	started := p.d.Clock.Now()
	chain := newChainCache(p.d.Contracts)
	final, ask, prior, err := p.resume(ctx, b.items, chain)
	if err != nil {
		return nil, prior.counts, nil, nil, asTyped(err, contracts.Retryable)
	}
	if b.fresh {
		final, ask = nil, b.items
	}
	if len(ask) == 0 {
		return final, prior.counts, nil, nil, nil
	}
	fill := newConidFiller(p.d.Broker, p.d.Resolver, p.d.Options)
	ts, err := p.targets(ctx, ask, chain, fill)
	if err != nil {
		return nil, prior.counts, nil, nil, asTyped(err, contracts.Retryable)
	}
	osi := osiByInstrument(ts)
	done, storedAdded := finalIDs(b.items, final)
	c := &Core{
		B: p.d.Broker, Clk: p.d.Clock, Params: DefaultPlanParams(), Slot: p.m.Slot, Chunk: p.m.Chunk, Retry: p.retry,
		Budget: time.Duration(p.m.BudgetMinutes) * time.Minute, Beat: time.Duration(p.m.HeartbeatSeconds) * time.Second,
		Log: p.d.Log, Flush: keepStoredPartial(prior.partial, p.d.Writer.InsertOptionOpen),
		Contracts: chain, Instruments: p.d.Instruments, Fill: fill, Gap: newGapRelister(fill, p.d.Pause, p.d.Log), Done: done, StoredAdded: storedAdded,
	}
	r := c.Pull(ctx, ts)
	c.logger().Info(r.Summary.String(), "key", b.subject)
	logKeyTiming(c.logger(), b.subject, p.d.Clock.Now().Sub(started), r)
	rows := slices.Concat(final, r.Rows)
	if r.Err != nil {
		return nil, prior.counts, osi, nil, asTyped(r.Err, contracts.Retryable)
	}
	if ctx.Err() != nil {
		return rows, prior.counts, osi, r.Holes, newErr(contracts.Retryable, "the run was cut: %v", context.Cause(ctx))
	}
	return rows, prior.counts, osi, r.Holes, nil
}

// targets builds the contracts of the items from the stored option contracts and instruments. An item whose
// contract cannot be built is a target with a Problem, which ends `error`.
func (p *pull) targets(ctx context.Context, items []contracts.OptionOpenItem, chain ContractLister, fill *conidFiller) ([]Target, error) {
	ids := map[int64]bool{}
	for _, it := range items {
		ids[int64(it.UnderlyingID)], ids[int64(it.InstrumentID)] = true, true
	}
	idList := make([]int64, 0, len(ids))
	for id := range ids {
		idList = append(idList, id)
	}
	insts, err := p.d.Instruments.Instruments(ctx, idList)
	if err != nil {
		return nil, err
	}
	conID, spec := conIDs(insts), specsOf(insts)
	refs := map[int64]map[int64]openquote.OptionRef{}
	var out []Target
	for _, it := range items {
		u, o := int64(it.UnderlyingID), int64(it.InstrumentID)
		if refs[u] == nil {
			list, err := chain.ListOptions(ctx, u)
			if err != nil {
				return nil, err
			}
			refs[u] = map[int64]openquote.OptionRef{}
			for _, r := range list {
				refs[u][r.InstrumentID] = r
			}
		}
		t := Target{Item: it, Currency: p.m.Currency}
		ref, hasRef := refs[u][o]
		us, hasU := spec[u]
		p.fillConID(ctx, fill, conID, spec, u, o, hasRef, ref)
		switch {
		case !hasU || conID[u] == 0 || conID[o] == 0:
			t.Problem = "NO_INSTRUMENT"
		case !hasRef:
			t.Problem = "NO_CONTRACT"
		default:
			exp, perr := time.Parse(time.DateOnly, string(ref.Expiry))
			strike, serr := strconv.ParseFloat(ref.Strike, 64)
			if perr != nil || serr != nil {
				t.Problem = "BAD_CONTRACT"
				break
			}
			if us.Currency != "" {
				t.Currency = us.Currency
			}
			t.Symbol, t.Expiry, t.Strike, t.Right = us.Name, exp, strike, Right(ref.Right)
			t.Under = broker.Contract{SecType: secOf(instrumentclass.KindStock), Symbol: us.Name, Exchange: p.m.Exchange, Currency: t.Currency, ConID: conID[u]}
			t.Option = broker.Contract{SecType: secOf(instrumentclass.KindOption), Symbol: us.Name, Exchange: QuoteExchange(ref.Currency, ref.Exchange),
				Currency: ref.Currency,
				Expiry:   strings.ReplaceAll(string(ref.Expiry), "-", ""), Strike: ref.Strike, Right: ref.Right,
				Multiplier: ref.Multiplier, TradingClass: ref.TradingClass, ConID: conID[o]}
		}
		if t.Symbol == "" {
			t.Symbol = us.Name
		}
		out = append(out, t)
	}
	return out, nil
}

// inRange is whether the numbers of the manifest are usable.
func (m pullTable) inRange() bool {
	return m.ID != "" && len(m.Slot) == 4 && m.Chunk >= 1 && m.MaxPerKey >= 1 && m.BudgetMinutes >= 1 && m.MinOKShare >= 0 && m.MinOKShare <= 1 &&
		m.MissingRateMax >= 0 && m.MissingRateMax <= 1
}

// logKeyTiming writes the one structured line of a finished key: where its time went. quote_ms is the time inside
// broker snapshot calls, write_ms the time in the store writes, total_ms the whole key, and wait_ms the rest (store
// reads, waiting for a slot or the rate limit). Every figure is in whole milliseconds.
func logKeyTiming(l *slog.Logger, key string, total time.Duration, r Result) {
	wait := max(total-r.QuoteTime-r.WriteTime, 0)
	l.Info("option_open key timing", "key", key, "wait_ms", wait.Milliseconds(), "quote_ms", r.QuoteTime.Milliseconds(),
		"write_ms", r.WriteTime.Milliseconds(), "total_ms", total.Milliseconds())
}

// fillConID sets conID[o] from the filler when the stored contract has no con id of its own, its underlying has one
// and its row is known; it stays 0 when the answer of the group lacks the contract.
func (p *pull) fillConID(ctx context.Context, fill *conidFiller, conID map[int64]int64, spec map[int64]store.InstrumentSpec,
	u, o int64, hasRef bool, ref openquote.OptionRef) {
	us, hasU := spec[u]
	if !hasU || !hasRef || conID[u] == 0 || conID[o] != 0 {
		return
	}
	cur := p.m.Currency
	if us.Currency != "" {
		cur = us.Currency
	}
	under := broker.Contract{SecType: secOf(instrumentclass.KindStock), Symbol: us.Name, Exchange: p.m.Exchange, Currency: cur, ConID: conID[u]}
	conID[o] = fill.conID(ctx, under, u, ref)
}

// specsOf maps an instrument id to its spec.
func specsOf(insts []store.Instrument) map[int64]store.InstrumentSpec {
	out := make(map[int64]store.InstrumentSpec, len(insts))
	for _, in := range insts {
		out[in.ID] = in.Spec
	}
	return out
}
