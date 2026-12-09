package fxrefresh

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// IntradayWrittenByPrefix starts the written_by of every row the intraday job writes; the store treats such a row as
// not final.
const IntradayWrittenByPrefix = "fx_intraday:"

//go:embed intraday.toml
var intradayBytes []byte

var _ NewFxIntradayFunc = NewIntraday

type intradayManifest struct {
	Version         int                  `toml:"version"`
	ID              string               `toml:"id"`
	IntervalMinutes int                  `toml:"interval_minutes"`
	SpanMinutes     int                  `toml:"span_minutes"`
	Pairs           []fxpairs.Pair       `toml:"pair"`
	Schedule        shared.ScheduleTable `toml:"schedule"`
}

type intradayJob struct {
	m     intradayManifest
	sched shared.Schedule
	loc   *time.Location
	pairs []fxpairs.Pair // the pairs flagged for intraday refresh
	b     broker.Broker
	w     bar.FxRateIntradayUpserter
	book  shared.ConIDBook // master.instrument_identifier, when w keeps it; nil means the broker answers every time
	clk   clock.Clock
	log   *slog.Logger
	// cal and calIDs are set by WithCalendars: the slots are then the sessions of these calendars instead of the
	// window of the manifest.
	cal    clock.Calendar
	calIDs []string
}

// NewIntraday builds the fx_intraday job from the embedded intraday.toml.
func NewIntraday(b broker.Broker, w bar.FxRateIntradayUpserter, clk clock.Clock) (contracts.Job, error) {
	if b == nil || w == nil || clk == nil {
		return nil, errors.New("fxrefresh: broker, writer and clock are required")
	}
	return buildIntraday(intradayBytes, b, w, clk)
}

func buildIntraday(raw []byte, b broker.Broker, w bar.FxRateIntradayUpserter, clk clock.Clock) (*intradayJob, error) {
	var m intradayManifest
	if err := toml.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("fxrefresh: intraday manifest: not valid TOML")
	}
	if m.ID == "" || m.IntervalMinutes <= 0 || m.IntervalMinutes > 24*60 {
		return nil, errors.New("fxrefresh: intraday manifest: id and interval_minutes (1 to 1440) are required")
	}
	if m.SpanMinutes < 0 || m.SpanMinutes >= 24*60 {
		return nil, errors.New("fxrefresh: intraday manifest: span_minutes must be 0 to 1439")
	}
	if len(m.Pairs) == 0 {
		m.Pairs = fxpairs.Default()
	}
	if err := fxpairs.Validate(m.Pairs); err != nil {
		return nil, fmt.Errorf("fxrefresh: intraday manifest: %w", err)
	}
	sched, err := shared.ParseSchedule("fxrefresh", m.Schedule)
	if err != nil {
		return nil, err
	}
	if m.Schedule.Anchor != shared.AnchorTime {
		return nil, errors.New("fxrefresh: intraday manifest: the schedule anchor must be time")
	}
	loc, err := time.LoadLocation(m.Schedule.Zone)
	if err != nil {
		return nil, errors.New("fxrefresh: intraday manifest: zone is unknown")
	}
	book, _ := w.(shared.ConIDBook)
	return &intradayJob{book: book, m: m, sched: sched, loc: loc, pairs: fxpairs.Intraday(m.Pairs), b: b, w: w, clk: clk, log: slog.Default()}, nil
}

// ID is the job id of the manifest.
func (j *intradayJob) ID() string { return j.m.ID }

// Schedule is the slot of the manifest as plain values.
func (j *intradayJob) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.sched.Schedule()
}

// RunBound is the longest time one run may take.
func (j *intradayJob) RunBound() time.Duration { return j.sched.RunBound() }

// RestartSensitive is false: a rerun is idempotent.
func (j *intradayJob) RestartSensitive() bool { return false }

// Repeat is the configured distance of two refresh slots and the span from the first slot to the last; the
// scheduler starts the job at every slot (runner.Repeated).
func (j *intradayJob) Repeat() (every, span time.Duration) {
	return time.Duration(j.m.IntervalMinutes) * time.Minute, time.Duration(j.m.SpanMinutes) * time.Minute
}

// slots are the refresh instants of day: the slot of the schedule (midnight of day in the zone plus the
// offset, as the scheduler reads it), then one every interval up to the span. A day that is not a date gives
// none.
func (j *intradayJob) slots(day string) []time.Time {
	d, err := time.Parse(dayLayout, day)
	if err != nil {
		return nil
	}
	_, _, _, offset := j.sched.Schedule()
	first := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, int(offset), j.loc)
	every, span := j.Repeat()
	out := []time.Time{first}
	for s := every; s <= span; s += every {
		out = append(out, first.Add(s))
	}
	return out
}

// slotLabel is the wall clock of a slot in the zone, as "HHMM".
func (j *intradayJob) slotLabel(at time.Time) string { return at.In(j.loc).Format("1504") }

// subject is the key of one pair at one slot: "JPY rate@1000".
func subject(pair, slot string) string { return pair + "@" + slot }

// splitSubject is the pair and the slot label of a key.
func splitSubject(s string) (pair, slot string, ok bool) {
	return strings.Cut(s, "@")
}

// slotAt is one refresh slot: its instant, and the close of the session it lies in (zero without a session).
type slotAt struct{ at, end time.Time }

// daySlots are the refresh slots of day. Without calendars they are those of the manifest; with them, one every
// interval from the open of each listed market's session of the day while the next slot still ends by its close,
// the slots of two overlapping sessions counted once. A day no market has a session on gives none.
func (j *intradayJob) daySlots(ctx context.Context, day string) ([]slotAt, error) {
	if j.cal == nil {
		var out []slotAt
		for _, at := range j.slots(day) {
			out = append(out, slotAt{at: at})
		}
		return out, nil
	}
	if _, err := time.Parse(dayLayout, day); err != nil {
		return nil, newErr(contracts.Permanent, "bad day %q", day)
	}
	every, _ := j.Repeat()
	var out []slotAt
	for _, id := range j.calIDs {
		s, err := j.cal.Session(ctx, id, contracts.Day(day))
		if err != nil {
			return nil, asTyped(err, contracts.Retryable)
		}
		if !s.IsSession {
			continue
		}
		for at := s.OpenAt; !at.Add(every).After(s.CloseAt); at = at.Add(every) {
			if i := slices.IndexFunc(out, func(o slotAt) bool { return o.at.Equal(at) }); i >= 0 {
				out[i].end = laterOf(out[i].end, s.CloseAt)
				continue
			}
			out = append(out, slotAt{at: at, end: s.CloseAt})
		}
	}
	slices.SortFunc(out, func(a, b slotAt) int { return a.at.Compare(b.at) })
	return out, nil
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Plan returns one key per pair flagged for intraday refresh and per refresh slot of the day, and a hash of
// the plan. The keys of a slot fall due at its instant (KeyDueAt), so each slot is a run of its own.
func (j *intradayJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	slots, err := j.daySlots(ctx, string(day))
	if err != nil {
		return nil, "", err
	}
	if len(slots) == 0 && j.cal == nil {
		return nil, "", newErr(contracts.Permanent, "bad day %q", day)
	}
	keys := make([]contracts.ExpectedKey, 0, len(j.pairs)*len(slots))
	names := make([]string, 0, len(j.pairs))
	for _, p := range j.pairs {
		names = append(names, p.Pair)
		for _, s := range slots {
			keys = append(keys, contracts.ExpectedKey{DatasetID: datasetID, SubjectKey: subject(p.Pair, j.slotLabel(s.at))})
		}
	}
	_, _, _, offset := j.sched.Schedule()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s\n%s\n%d\n%d\n%s\n%s",
		j.m.ID, j.m.Version, day, offset, j.m.IntervalMinutes, j.m.SpanMinutes, strings.Join(names, ","), strings.Join(j.calIDs, ","))))
	return keys, hex.EncodeToString(sum[:]), nil
}

// slotOf is the slot of day that has the label, from slots.
func (j *intradayJob) slotOf(slots []slotAt, label string) (slotAt, bool) {
	i := slices.IndexFunc(slots, func(s slotAt) bool { return j.slotLabel(s.at) == label })
	if i < 0 {
		return slotAt{}, false
	}
	return slots[i], true
}

// KeyDueAt is the slot instant of a key of day (runner.KeyDue): before it the key is held.
func (j *intradayJob) KeyDueAt(day, subjectKey string) (time.Time, bool) {
	_, label, ok := splitSubject(subjectKey)
	if !ok {
		return time.Time{}, false
	}
	// The interface has no context; a calendar read is a lookup of stored sessions.
	slots, err := j.daySlots(context.Background(), day)
	if err != nil {
		return time.Time{}, false
	}
	s, ok := j.slotOf(slots, label)
	return s.at, ok
}

// Run takes one Snapshot of the pairs of the keys, with bid and ask, and upserts the mid as the row of today (the
// date of the clock in the zone) with the quote instant of the clock. A pair without both sides is left out and the
// run fails retryably when no pair got a value; a row the end-of-day job wrote is not touched by the store. A key of
// an earlier day has no intraday value left to take (NoValue); a key whose slot has not come (a forced run from the
// console) is left out without a broker call, so an empty answer keeps it missing for its own slot.
func (j *intradayJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var res contracts.JobResult
	now := j.clk.Now().UTC()
	slots, err := j.daySlots(ctx, string(day))
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	if j.pastDay(day, slots, now) {
		return contracts.JobResult{Err: newErr(contracts.NoValue, "slot of %s is past", day)}
	}
	var asked []fxpairs.Pair
	slot := ""
	for _, k := range keys {
		name, label, ok := splitSubject(k.SubjectKey)
		p, known := j.pairOf(name)
		s, slotKnown := j.slotOf(slots, label)
		if !ok || !known || !slotKnown {
			return contracts.JobResult{Err: newErr(contracts.Permanent, "unknown key %q", k.SubjectKey)}
		}
		if s.at.After(now) || (!s.end.IsZero() && now.After(s.end)) {
			continue
		}
		if !slices.ContainsFunc(asked, func(a fxpairs.Pair) bool { return a.Pair == p.Pair }) {
			asked = append(asked, p)
		}
		slot = max(slot, label)
	}
	if len(asked) == 0 {
		return res
	}
	cs, terr := j.resolve(ctx, asked)
	if terr != nil {
		return contracts.JobResult{Err: terr}
	}
	qs, err := j.b.Snapshot(ctx, broker.KindSnapshot, cs)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}
	}
	if len(qs) != len(cs) {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "snapshot answered %d quotes for %d contracts", len(qs), len(cs))}
	}
	d, _ := time.Parse(dayLayout, string(day))
	var rows []contracts.FxRate
	for i, q := range qs {
		rate, ok := mid(q)
		if !ok {
			j.log.Warn("fx_intraday: no usable bid and ask", "pair", asked[i].Pair)
			continue
		}
		rows = append(rows, contracts.FxRate{
			Pair: asked[i].Pair, Rate: rate, RateDay: types.SerializableDate{Time: d},
			ReceivedAt: now, QuotedAt: now, Source: sourceMidpoint,
		})
	}
	res.Returned = len(rows)
	if len(rows) == 0 {
		res.Err = newErr(contracts.Retryable, "no pair has both bid and ask")
		return res
	}
	by := IntradayWrittenByPrefix + string(day) + ":" + slot
	if _, err := j.w.UpsertFxRatesIntraday(ctx, rows, by); err != nil {
		res.Err = asTyped(err, contracts.Retryable)
		return res
	}
	res.Usable = len(rows)
	return res
}

// pastDay reports that no slot of day is left to take: with the manifest window, day is before today in the zone of
// the job; with calendars, every session of the day has closed.
func (j *intradayJob) pastDay(day contracts.Day, slots []slotAt, now time.Time) bool {
	if j.cal == nil {
		return string(day) < now.In(j.loc).Format(dayLayout)
	}
	return len(slots) > 0 && !slices.ContainsFunc(slots, func(s slotAt) bool { return !now.After(s.end) })
}

func (j *intradayJob) pairOf(name string) (fxpairs.Pair, bool) {
	for _, p := range j.pairs {
		if p.Pair == name {
			return p, true
		}
	}
	return fxpairs.Pair{}, false
}

// mid is the mean of bid and ask as decimal text; both must be set, positive and finite, the ask not below the bid.
func mid(q broker.Quote) (string, bool) {
	if q.Bid == nil || q.Ask == nil {
		return "", false
	}
	b, a := *q.Bid, *q.Ask
	for _, v := range []float64{b, a} {
		if !(v > 0) || math.IsInf(v, 0) {
			return "", false
		}
	}
	if a < b {
		return "", false
	}
	rb, _ := new(big.Rat).SetString(strconv.FormatFloat(b, 'f', -1, 64))
	ra, _ := new(big.Rat).SetString(strconv.FormatFloat(a, 'f', -1, 64))
	m := new(big.Rat).Quo(new(big.Rat).Add(rb, ra), big.NewRat(2, 1))
	text := m.FloatString(8)
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text, true
}

// resolve gives every contract of the snapshot its con_id: the one of master.instrument_identifier, else one broker
// lookup whose answer is written back there.
func (j *intradayJob) resolve(ctx context.Context, pairs []fxpairs.Pair) ([]broker.Contract, contracts.TypedError) {
	cs := make([]broker.Contract, len(pairs))
	for i, p := range pairs {
		c, terr := pairContract(ctx, j.book, j.b, p)
		if terr != nil {
			return nil, terr
		}
		cs[i] = c
	}
	return cs, nil
}
