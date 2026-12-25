package ivhistory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"
	_ "time/tzdata" // America/New_York must load on a host without zoneinfo

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/google/uuid"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

const (
	originIbkr   = "ibkr"
	cutoff       = "session_close"
	inputTable   = "ibkr.bars"
	reasonNoIn   = 1
	reasonBadIn  = 5
	unitDecimal  = "decimal"
	stateOk      = "ok"
	stateMissing = "missing_input"
)

// setString sets a string-kinded enum field of the generated record from text.
func setString[T ~string](dst *T, v string) { *dst = T(v) }

func grow[E any](s *[]E) *E {
	var z E
	*s = append(*s, z)
	return &(*s)[len(*s)-1]
}

// noDataAnswer is the broker's answer that there is no data; any other error of Bars means they were not fetched.
type noDataAnswer interface {
	error
	NoDataText() string
}

// placeholderText is the reason of a day the broker answered with its placeholder.
const placeholderText = "placeholder implied volatility"

// noValueError ends a key whose day the broker answered without a value: it confirmed to have no data, or it gave the
// placeholder. Its reason, which the runner writes into the run record, is the text of the broker or placeholderText.
type noValueError struct{ text string }

func (e noValueError) Error() string           { return "ivhistory: " + e.text }
func (noValueError) Kind() contracts.ErrorKind { return contracts.NoValue }
func (e noValueError) ReasonCode() string      { return e.text }

func isOk(r contracts.ReadingRecord) bool { return string(r.State) == stateOk }

// keyRun is what runKey leaves for one key: the rows to write, the stored readings it saw, its failure and, when
// the broker answered the day without a value, the reason of that.
type keyRun struct {
	rows []contracts.ReadingRecord
	have map[string]contracts.ReadingRecord
	err  contracts.TypedError

	noValue string
}

// Run pulls the bars of the names of keys and stores the readings of all of them in one UpsertReadings call.
// A key's failure does not stop the others; the result carries the first failure, a Retryable one before a
// Permanent one. A call of one key whose day the broker answered without a value (no data, or the placeholder) ends
// with a NoValue error after its write. Returned is the number of keys that hold a reading of the day (ok or missing) and Usable those
// whose reading of the day is ok. A failed write fails the keys that had rows in it.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	up, ok := j.w.(readingkey.ReadingUpserter)
	if !ok {
		return contracts.JobResult{Err: newErr(contracts.Retryable, "ivhistory: the readings store has no UpsertReadings method")}
	}
	dayTime, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "bad day")}
	}
	var res contracts.JobResult
	fail := func(e contracts.TypedError) {
		if e != nil && (res.Err == nil || (res.Err.Kind() != contracts.Retryable && e.Kind() == contracts.Retryable)) {
			res.Err = e
		}
	}
	runs := make([]keyRun, len(keys))
	var all []contracts.ReadingRecord
	for i, k := range keys {
		runs[i] = j.runKey(ctx, day, dayTime, k)
		all = append(all, runs[i].rows...)
	}
	var werr contracts.TypedError
	if len(all) > 0 {
		if _, err := up.UpsertReadings(ctx, all); err != nil {
			werr = asTyped(err, contracts.Retryable)
		}
	}
	for _, kr := range runs {
		if kr.err != nil {
			fail(kr.err)
			continue
		}
		if werr != nil && len(kr.rows) > 0 {
			fail(werr)
			continue
		}
		for _, r := range kr.rows {
			kr.have[r.Day.Format(dayLayout)] = r
		}
		res.Returned++
		// A NoValue error marks every key of its call, so only a call of one key ends with it.
		if len(keys) == 1 && kr.noValue != "" {
			res.Err = noValueError{text: kr.noValue}
		}
		if today, ok := kr.have[string(day)]; ok && isOk(today) {
			res.Usable++
		}
	}
	return res
}

func (j *job) runKey(ctx context.Context, day contracts.Day, dayTime time.Time, k contracts.ExpectedKey) keyRun {
	name, ok := j.nameOf(k)
	if !ok {
		return keyRun{err: newErr(contracts.Permanent, "unknown key %q", k.SubjectKey)}
	}
	from := contracts.Day(dayTime.AddDate(0, 0, -j.m.LookbackDays).Format(dayLayout))
	stored, err := j.r.LatestReadings(ctx, j.m.Reading, kindUnderlying, name, from, day)
	if err != nil {
		return keyRun{err: asTyped(err, contracts.Retryable)}
	}
	have := map[string]contracts.ReadingRecord{}
	// newest is the newest day the source has answered: an ok reading, or a placeholder stored as bad_input.
	var newest time.Time
	for _, s := range stored {
		have[s.Day.Format(dayLayout)] = s
		if (isOk(s) || (hasFloor(j.contract[name]) && hasReason(s, reasonBadIn))) && s.Day.After(newest) {
			newest = s.Day.Time
		}
	}
	// A US or Japanese name asked for today before the close of its market cannot have today's reading: ask the days before
	// it only, and only when there is a gap there.
	last := day
	if prev, skip, early := j.beforeClose(name, dayTime, newest); skip {
		return keyRun{have: have}
	} else if early {
		dayTime, last = prev, contracts.Day(prev.Format(dayLayout))
	}
	// The window runs from the day after the newest answered reading through the day; any other stored missing reading
	// does not move its start, so a repair of that day is inside it.
	days := j.m.BackfillDays
	if !newest.IsZero() {
		gap := int(dayTime.Sub(newest).Hours()/24 + 0.5)
		days = min(max(gap, j.m.DailyDays), j.m.BackfillDays)
	}
	q := broker.BarQuery{Contract: j.contract[name], Kind: broker.BarOptionImpliedVol, DurationDays: days}
	if last != day || dayTime.Before(j.clk.Now().UTC().Truncate(24*time.Hour)) {
		q.End = string(last)
	}
	bars, noData, err := j.ask(ctx, q)
	if err != nil {
		return keyRun{err: asTyped(err, contracts.Retryable)}
	}
	now := j.clk.Now().UTC()
	runID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(string(day)+"|"+j.m.ID+"|"+cutoff)).String()
	rows, arrived, placeholder, terr := j.barReadings(name, bars, have, string(last), now, runID)
	if terr != nil {
		return keyRun{err: terr}
	}
	if !arrived && last == day {
		rows = j.add(rows, have, j.missing(name, dayTime, "", reasonNoIn, now, runID))
	}
	kr := keyRun{rows: rows, have: have}
	// Only a day that was asked for and holds no ok reading is answered without a value.
	if last == day && !isOk(have[string(day)]) {
		kr.noValue = noValueOf(noData, placeholder)
	}
	return kr
}

// noValueOf is the reason of an answer that gave a day no value, empty when it was not such an answer.
func noValueOf(noData noDataAnswer, placeholder bool) string {
	switch {
	case noData != nil:
		return noData.NoDataText()
	case placeholder:
		return placeholderText
	}
	return ""
}

// ask gets the bars of q. An answer that there is no data is no error: it gives no bars and the answer itself.
func (j *job) ask(ctx context.Context, q broker.BarQuery) ([]broker.Bar, noDataAnswer, error) {
	bars, err := j.h.Bars(ctx, q)
	if noData, ok := errors.AsType[noDataAnswer](err); ok {
		return nil, noData, nil
	}
	return bars, nil, err
}

// barReadings gives the rows to write for the bars up to the day last; arrived reports a bar of that day and
// placeholder that this bar is the placeholder.
func (j *job) barReadings(
	name string, bars []broker.Bar, have map[string]contracts.ReadingRecord, last string, now time.Time, runID string,
) (rows []contracts.ReadingRecord, arrived, placeholder bool, terr contracts.TypedError) {
	for _, b := range bars {
		d, err := time.Parse(dayLayout, b.Day)
		if err != nil {
			return nil, false, false, newErr(contracts.Permanent, "bad bar day")
		}
		if b.Day > last {
			continue
		}
		if b.Day == last {
			arrived, placeholder = true, j.isPlaceholder(name, b.Close)
		}
		rows = j.add(rows, have, j.reading(name, d, b.Close, now, runID))
	}
	return rows, arrived, placeholder, nil
}

// isPlaceholder reports whether closePx of name is the placeholder of a Japanese stock.
func (j *job) isPlaceholder(name, closePx string) bool {
	return hasFloor(j.contract[name]) && j.m.floor.holds(closePx)
}

// closeOf is the zone and the local close hour and minute of the market of a name; ok is false for a market
// whose close the job does not wait for.
func closeOf(m instrumentclass.Market) (zone string, hour, minute int, ok bool) {
	switch m {
	case instrumentclass.MarketUS:
		return "America/New_York", 16, 0, true
	case instrumentclass.MarketJP:
		return "Asia/Tokyo", 15, 30, true
	case instrumentclass.MarketEU, instrumentclass.MarketFX:
		return "", 0, 0, false
	}
	return "", 0, 0, false
}

// beforeSessionClose reports a US or Japanese name asked for the date of the clock of the job in the zone of its
// market while that clock is before the close there. A half day closes earlier, so the rule is late on it and
// never early.
func (j *job) beforeSessionClose(name string, dayTime time.Time) bool {
	c := j.contract[name]
	cl, err := instrumentclass.Classify(instrumentclass.Input{Kind: c.SecType, Currency: c.Currency, Exchange: c.Exchange, Symbol: c.Symbol})
	if err != nil {
		return false
	}
	zone, hour, minute, ok := closeOf(cl.Market)
	if !ok {
		return false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return false
	}
	now := j.clk.Now().In(loc)
	if dayTime.Format(dayLayout) != now.Format(dayLayout) {
		return false
	}
	return now.Hour()*60+now.Minute() < hour*60+minute
}

// beforeClose decides a US or Japanese name asked for a day that is not over: early is set with prev, the day before, as the
// last day to ask; skip is set when the name has no gap before the day, so nothing is asked.
func (j *job) beforeClose(name string, dayTime, newest time.Time) (prev time.Time, skip, early bool) {
	if !j.beforeSessionClose(name, dayTime) {
		return dayTime, false, false
	}
	prev = dayTime.AddDate(0, 0, -1)
	lastWeekday := prev
	for lastWeekday.Weekday() == time.Saturday || lastWeekday.Weekday() == time.Sunday {
		lastWeekday = lastWeekday.AddDate(0, 0, -1)
	}
	return prev, !newest.IsZero() && !newest.Before(lastWeekday), true
}

func hasReason(r contracts.ReadingRecord, code int) bool {
	return r.ReasonCode != nil && *r.ReasonCode == code
}

// add appends rec unless a reading of its day is stored already: a stored ok one is kept, a stored missing
// one is replaced by an ok one at the next rev, and a missing one is stored over a missing one only when a bad_input
// answers a no_input. The row goes to the version of the stored one when that is newer, or it would stay hidden. A day
// is pending once: a later bar of a day replaces the pending row of that day, so no key is twice in a call.
func (j *job) add(rows []contracts.ReadingRecord, have map[string]contracts.ReadingRecord, rec contracts.ReadingRecord) []contracts.ReadingRecord {
	old, ok := have[rec.Day.Format(dayLayout)]
	if ok {
		answers := hasReason(old, reasonNoIn) && hasReason(rec, reasonBadIn)
		if isOk(old) || (!isOk(rec) && !answers) {
			return rows
		}
		rec.Rev = old.Rev + 1
		rec.Version = max(rec.Version, old.Version)
	}
	for i, r := range rows {
		if r.Day.Equal(rec.Day.Time) {
			rows[i] = rec
			return rows
		}
	}
	return append(rows, rec)
}

// reading is the reading of one bar: ok with the stored text of its close, else (a refused close or the placeholder of a
// Japanese stock) missing bad_input.
func (j *job) reading(name string, day time.Time, closePx string, now time.Time, runID string) contracts.ReadingRecord {
	text, err := j.ivText(closePx)
	if err != nil || j.isPlaceholder(name, closePx) {
		return j.missing(name, day, closePx, reasonBadIn, now, runID)
	}
	rec := j.base(name, day, closePx, now, runID)
	setString(&rec.State, stateOk)
	rec.Value = &text
	return rec
}

func (j *job) missing(name string, day time.Time, closePx string, code int, now time.Time, runID string) contracts.ReadingRecord {
	rec := j.base(name, day, closePx, now, runID)
	setString(&rec.State, stateMissing)
	rec.ReasonCode = &code
	return rec
}

// base is the reading of name and day without its state: one input row, the bar of the day.
func (j *job) base(name string, day time.Time, closePx string, now time.Time, runID string) contracts.ReadingRecord {
	d := day.Format(dayLayout)
	sum := sha256.Sum256([]byte(inputTable + "|" + name + "|" + d + "|" + closePx))
	rec := contracts.ReadingRecord{
		Name: j.m.Reading, Version: j.m.ReadingVersion, SubjectKind: kindUnderlying, Subject: name,
		Day: types.SerializableDate{Time: day}, Cutoff: cutoff, Rev: 1,
		JobRunID: runID, RecordedAt: now, RowsSha256: hex.EncodeToString(sum[:]),
	}
	setString(&rec.Unit, unitDecimal)
	setString(&rec.Origin, originIbkr)
	in := grow(&rec.Inputs)
	in.InputTable, in.Keys = inputTable, []string{name + "|" + d}
	in.CodeVersion, in.ConventionVersion = j.m.ID+"_v1", j.m.Convention
	return rec
}
