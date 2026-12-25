package computefigures

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	tableSeriesPoint = "obs.series_point"
	tableReadings    = "readings.reading"
)

// errMissingInput is the cause of the retryable error of a key whose reading is stored as missing_input.
var errMissingInput = errors.New("the input is missing")

// runState is one Run: what it has stored and the first failure.
type runState struct {
	j   *job
	ctx context.Context
	// kept is ctx without its cancellation, for the read back of what a cut run has stored.
	kept     context.Context
	day      contracts.Day
	returned int
	usable   int
	failed   int
	// openMissing is set on the state of a Run: a key whose reading is stored as missing_input is not done, so it
	// ends as a Retryable failure. The throwaway states of earlier days leave it unset.
	openMissing bool
	// missingErr is the first such failure; it is the run's error only when no other failure was recorded, so a
	// missing input never hides a configuration or store failure.
	missingErr contracts.TypedError
	// settledErr is the first key settled as missing; it is the run's error only when nothing else failed.
	settledErr contracts.TypedError
	firstErr   contracts.TypedError
	// marks are the marks of the keys of the day, read once.
	marks map[contracts.ExpectedKey]store.PresentStatus
}

func (r *runState) fail(kind contracts.ErrorKind, err error) {
	r.failed++
	if r.firstErr == nil || (r.firstErr.Kind() != contracts.Retryable && kind == contracts.Retryable) {
		r.firstErr = &typedError{kind: kind, err: err}
	}
}

// failStore records a failed read or write: a store error is retryable, a cancelled context too.
func (r *runState) failStore(err error) { r.fail(contracts.Retryable, err) }

func fnum(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// hashLines is the sha256 of the sorted lines, the rows_sha256 of a reading.
func hashLines(lines []string) string {
	sorted := append([]string(nil), lines...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])
}

// lookbackDays is the number of calendar days of inputs a series figure reads before the as-of day.
func lookbackDays(rule compute.Rule) int {
	if rule.Years > 0 {
		return rule.Years*366 + 7
	}
	return 2*max(rule.Window, rule.N) + 14
}

// runMarket computes the figures on FRED series.
//
// FRED publishes a day late: a figure uses the newest point on or before the as-of day, within the rule's
// MaxAgeDays, and carries that point's day in its data_day tag. A point older than the session day is no failure.
func (r *runState) runMarket(ts []target) {
	for _, t := range ts {
		if r.ctx.Err() != nil {
			r.failStore(r.ctx.Err())
			return
		}
		r.marketDay(t)
		// recomputeMissing first: the catch-up would fill a missing day without noting it as recovered.
		r.recomputeMissing(t, func(sub *runState, t target) { sub.marketDay(t) })
		r.catchUpMarket(t)
	}
}

// marketDay computes and stores the figure of t for the day of r.
func (r *runState) marketDay(t target) {
	from := shiftDay(r.day, -r.j.windowDays(t.rule.ID, tableSeriesPoint))
	var series []compute.Series
	var reads []seriesRead
	var lines []string
	for _, id := range t.spec.Series {
		sr, err := r.readSeries(id, from, r.day)
		if err != nil {
			r.failStore(err)
			return
		}
		series = append(series, sr.series)
		reads = append(reads, sr)
		lines = append(lines, sr.lines...)
	}
	t.needs = r.needs(t, r.marketHeld(t, series))
	lines = append(lines, "method|"+t.spec.Method+"|"+strings.Join(t.spec.Series, "|"))
	hash := r.j.inputHash(lines, t.rule.ID)
	if r.unchanged(t, hash) {
		return
	}
	var f compute.Figure
	switch t.spec.Method {
	case methodRatio:
		f = r.j.figs.Ratio(t.rule.ID, series[0], series[1], r.day)
	case methodPercent:
		f = r.j.figs.PercentileInYears(t.rule.ID, series[0], r.day)
	default:
		f = r.j.figs.MovingAverageGap(t.rule.ID, series[0], r.day)
	}
	r.store(t, f, hash, []input{{table: tableSeriesPoint, keys: t.spec.Series}},
		withSource(figureParams(t.rule, false), sourceTag(reads)))
}

// marketHeld is what the store holds of the series of a market figure. A ratio needs both of one day, so there a
// series behind the other is lacking too, and a zero denominator is unreliable.
func (r *runState) marketHeld(t target, series []compute.Series) map[string]held {
	floor, ratio := r.oldestAccepted(t), t.spec.Method == methodRatio
	if ratio {
		for _, s := range series {
			floor = max(floor, newestClose(s))
		}
	}
	got := map[string]held{}
	for i, id := range t.spec.Series {
		haveSeries(got, id, series[i], floor)
		if ratio && i == 1 && len(series[i]) > 0 && series[i][len(series[i])-1].Value == 0 {
			got[tableSeriesPoint+"|"+id] = held{unreliable: true}
		}
	}
	return got
}

// runIvStats computes the IV rank and the IV percentile of each subject from the stored market.iv_ibkr readings: the
// newest 252 valid values before the as-of day and the value of the day. No ok reading of the as-of day gives no_input,
// or bad_input when the day holds a placeholder stored as such, so a value of an older source or an older day is never
// kept.
func (r *runState) runIvStats(ts []target) {
	src := r.j.m.IvIbkr
	for _, t := range ts {
		if r.ctx.Err() != nil {
			r.failStore(r.ctx.Err())
			return
		}
		from := shiftDay(r.day, -r.j.windowDays(t.rule.ID, datasetReadings))
		rows, err := r.j.stores.Readings.LatestReadings(r.ctx, src, kindUnderlying, t.subj.name, from, r.day)
		if err != nil {
			r.failStore(fmt.Errorf("computefigures: %s readings: %w", src, err))
			continue
		}
		var series compute.Series
		var lines []string
		todayOK := false
		for _, rec := range rows {
			if rec.State != "ok" || rec.Value == nil {
				continue
			}
			v, perr := strconv.ParseFloat(*rec.Value, 64)
			if perr != nil {
				continue
			}
			d := dayOf(rec.Day)
			series = append(series, compute.Point{Day: d, Value: v})
			lines = append(lines, string(d)+"|"+*rec.Value)
			if d == r.day {
				todayOK = true
			}
		}
		key := src + "|" + kindUnderlying + "|" + t.subj.name
		// an IV rank sees its window of values and today, no older one
		if n := t.rule.Window + 1; t.rule.Window > 0 && len(lines) > n {
			lines = lines[len(lines)-n:]
		}
		lines = append(lines, "input|"+key)
		if !todayOK {
			lines = append(lines, "today|"+string(noImplied(rows, r.day)))
		}
		t.needs = r.needs(t, map[string]held{datasetReadings + "|" + key: {
			lacking: !todayOK, unreliable: !todayOK && noImplied(rows, r.day) == compute.BadInput}})
		hash := r.j.inputHash(lines, t.rule.ID)
		if r.unchanged(t, hash) {
			continue
		}
		var f compute.Figure
		switch {
		case !todayOK:
			f = r.missing(t, noImplied(rows, r.day), "")
		case t.rule.ID == r.j.m.IvpIbkr:
			f = r.j.figs.IvPercentile(t.rule.ID, series, r.day)
		default:
			f = r.j.figs.IvRank(t.rule.ID, series, r.day)
		}
		r.store(t, f, hash, []input{{table: tableReadings, keys: []string{key}}}, figureParams(t.rule, false))
	}
}

// noImplied is why the day has no usable implied volatility: bad_input when its reading is stored as such, else
// no_input.
func noImplied(rows []contracts.ReadingRecord, day contracts.Day) compute.Reason {
	for _, rec := range rows {
		if dayOf(rec.Day) == day && rec.ReasonCode != nil && *rec.ReasonCode == reasonCode(compute.BadInput) {
			return compute.BadInput
		}
	}
	return compute.NoInput
}

// missing is the figure the job itself finds missing, before the core is asked.
func (r *runState) missing(t target, reason compute.Reason, dataDay contracts.Day) compute.Figure {
	return compute.Figure{ID: t.rule.ID, Version: t.rule.Version, Subject: t.subj.name, Day: r.day, DataDay: dataDay,
		Status: compute.StatusMissing, Reason: reason}
}

func reasonCode(r compute.Reason) int {
	switch r {
	case compute.NoInput:
		return 1
	case compute.ShortHistory:
		return 2
	case compute.StaleInput:
		return 3
	case compute.ZeroRange:
		return 4
	case compute.BadInput:
		return 5
	default:
		return 5
	}
}

// store builds the reading of f and writes it: an equal state, reason and rows_sha256 of the newest rev is
// skipped, anything else is written as the next rev.
func (r *runState) store(t target, f compute.Figure, rowsHash string, in []input, ps paramsOf) {
	rec, err := r.record(t, f, rowsHash, in, r.settleParams(ps, t.needs))
	if err != nil {
		r.fail(contracts.Permanent, err)
		return
	}
	prev, err := r.j.stores.Readings.LatestReadings(r.ctx, rec.Name, rec.SubjectKind, rec.Subject, r.day, r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: readings: %w", err))
		return
	}
	rec.Rev = 1
	if n := len(prev); n > 0 {
		p := prev[n-1]
		if p.State == rec.State && p.RowsSha256 == rec.RowsSha256 && sameReason(p.ReasonCode, rec.ReasonCode) &&
			tagParam(p, paramInputState) == tagParam(rec, paramInputState) {
			r.computed(t, rec, rowsHash)
			return
		}
		// A correction of a figure is a newer version of it: a recompute writes over that one, or it stays hidden.
		rec.Rev, rec.Version = p.Rev+1, max(rec.Version, p.Version)
		if p.State == "ok" && rec.State == "missing_input" {
			// the store keeps an ok against a missing_input: make no call, so no rev is spent on it.
			slog.Warn("computefigures: the earlier ok is kept against a missing reading", "name", rec.Name,
				"subject", rec.Subject, "day", string(r.day))
			r.j.discarded.put(discardedKey(rec.Name, rec.SubjectKind, rec.Subject, r.day), rowsHash)
			if r.note(t, rowsHash) {
				r.usable++
			}
			return
		}
	}
	if _, err := upsertReadings(r.ctx, r.j.stores, []contracts.ReadingRecord{rec}); err != nil {
		r.failStore(fmt.Errorf("computefigures: insert readings: %w", err))
		return
	}
	r.computed(t, rec, rowsHash)
}

// computed records in the work ledger that the stored reading rec of t comes from the inputs of hash, and counts it.
func (r *runState) computed(t target, rec contracts.ReadingRecord, hash string) {
	if r.note(t, hash) {
		r.counted(t, rec)
	}
}

// note tells the work ledger of a computation; false when it cannot be recorded, which fails the run.
func (r *runState) note(t target, hash string) bool {
	if err := noteComputed(r.ctx, r.day, t.rule.ID, t.subj.kind, t.subj.name, hash, t.rule.Version); err != nil {
		r.failStore(err)
		return false
	}
	return true
}

// counted accounts for a key whose reading is stored: an ok reading is usable. A missing_input reading is stored
// for the page but the key is not done: it is a retryable failure, so the reconciler keeps the key open and runs it
// again within its retry cap, and the Postcondition (ok only) never marks it.
func (r *runState) counted(t target, rec contracts.ReadingRecord) {
	if rec.State == "missing_input" && r.openMissing {
		r.openMissingKey(t, rec)
	}
	r.usable++
}

func sameReason(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// record builds the reading of f at rev 0. A value the units cannot write is stored as bad_input, and ps
// then sees the figure as missing.
func (r *runState) record(t target, f compute.Figure, rowsHash string, in []input, ps paramsOf) (contracts.ReadingRecord, error) {
	rule := t.rule
	rec := contracts.ReadingRecord{
		Name: rule.ID, Version: rule.Version, SubjectKind: t.subj.kind, Subject: t.subj.name,
		Day: dateOf(r.day), Currency: "",
		Origin: "compute_figures", Cutoff: slotName,
		JobRunID:   uuid.NewSHA1(uuid.NameSpaceOID, []byte(string(r.day)+"|"+r.j.m.ID+"|"+slotName)).String(),
		RecordedAt: r.j.clk.Now().UTC(), RowsSha256: rowsHash,
	}
	if f.Status == compute.StatusOK {
		text, err := r.j.units.RoundHalfEven(f.Value, rule.Scale)
		if err != nil {
			f.Status, f.Reason = compute.StatusMissing, compute.BadInput
		} else {
			rec.State, rec.Value = "ok", &text
		}
	}
	if f.Status != compute.StatusOK {
		code := reasonCode(f.Reason)
		rec.State, rec.ReasonCode = "missing_input", &code
	}
	setString(&rec.Unit, rule.Unit)
	for _, i := range in {
		e := grow(&rec.Inputs)
		e.InputTable, e.Keys, e.CodeVersion, e.ConventionVersion = i.table, i.keys, rule.Hash, rule.Convention
	}
	for _, p := range ps(f) {
		e := grow(&rec.Parameters)
		e.Param, e.ValueNum, e.ValueTag = p.name, p.num, p.tag
	}
	return rec, nil
}

type input struct {
	table string
	keys  []string
}

type param struct {
	name string
	num  *float64
	tag  *string
}

// grow appends a zero element to *s and returns it, so the generated element types need no name here.
func grow[E any](s *[]E) *E {
	var z E
	*s = append(*s, z)
	return &(*s)[len(*s)-1]
}

// setString sets a string-kinded enum field from text.
func setString[T ~string](dst *T, v string) { *dst = T(v) }

// paramsOf builds the parameters of a reading from the figure as stored.
type paramsOf func(f compute.Figure) []param

// figureParams is the parameter list of an IV30 or a market figure.
func figureParams(rule compute.Rule, iv30 bool) paramsOf {
	return func(f compute.Figure) []param { return parameters(rule, iv30, f) }
}

func parameters(rule compute.Rule, iv30 bool, f compute.Figure) []param {
	num := func(name string, v int) param {
		x := float64(v)
		return param{name: name, num: &x}
	}
	tag := func(name, v string) param { return param{name: name, tag: &v} }
	var ps []param
	if f.DataDay != "" {
		ps = append(ps, tag("data_day", string(f.DataDay)))
	}
	ps = append(ps, num("observations", f.Observations))
	if iv30 && f.Status == compute.StatusOK {
		ps = append(ps, tag("stale_rate", strconv.FormatBool(f.StaleRate)))
	}
	if rule.Window > 0 {
		ps = append(ps, num("window", rule.Window))
	}
	if rule.Years > 0 {
		ps = append(ps, num("years", rule.Years))
	}
	return ps
}
