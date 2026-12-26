package macroevents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

var _ NewMacroEventsFunc = New

const (
	sourceFRED = "fred"
	sourceFile = "file"
	// handMargin is the days of official dates left below which the hand file needs its next year.
	handMargin = 45
)

type job struct {
	m    manifest
	hand []handSource
	src  ReleaseSource
	w    macroevent.Writer
	clk  clock.Clock
	log  *slog.Logger
}

// New builds the macro_events job from the embedded job.toml.
func New(src ReleaseSource, w macroevent.Writer, clk clock.Clock) (contracts.Job, error) {
	m, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	hand, err := parseHand(handBytes)
	if err != nil {
		return nil, err
	}
	return &job{m: m, hand: hand, src: src, w: w, clk: clk, log: slog.Default()}, nil
}

// ID is the job id of the manifest.
func (j *job) ID() string { return j.m.ID }

// report collects what one run did, kind by kind.
type report struct {
	returned, usable int
	lines, held      []string
	firstErr         error
	failed           []string
}

func (r *report) fail(kind string, err error) {
	r.failed = append(r.failed, kind)
	if r.firstErr == nil {
		r.firstErr = fmt.Errorf("macroevents: %s: %w", kind, err)
	}
}

// replace calls ReplaceFuture for one kind and notes the last date and a hold.
func (j *job) replace(ctx context.Context, r *report, day contracts.Day, kind, src string, evs []macroevent.Event) {
	out, err := j.w.ReplaceFuture(ctx, kind, src, day, evs)
	if err != nil {
		r.fail(kind, err)
		return
	}
	r.returned += len(evs)
	r.usable += len(evs)
	last := "none"
	for _, e := range evs {
		if last == "none" || string(e.Date) > last {
			last = string(e.Date)
		}
	}
	line := kind + " last " + last
	if src == sourceFile && !slices.Contains(fileKinds, kind) {
		line += " (来自官方日程文件)"
	}
	r.lines = append(r.lines, line)
	if out.Held {
		r.held = append(r.held, kind)
	}
}

// Run fetches the FRED kinds one at a time, then writes the file kinds. A kind whose fetch fails is left
// unchanged and reported; the others are still written.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	want := map[string]bool{}
	for _, k := range keys {
		want[k.SubjectKey] = true
	}
	wanted := func(kind string) bool { return len(want) == 0 || want[kind] }
	rep := &report{}
	files := fileEvents(j.hand)
	for _, rl := range releases {
		if !wanted(rl.kind) {
			continue
		}
		j.warnRunningOut(rl.kind, files[rl.kind], day)
		dates, err := j.src.Dates(ctx, rl.id, day)
		if err != nil {
			rep.fail(rl.kind, err)
			continue
		}
		evs := make([]macroevent.Event, 0, len(dates))
		for _, d := range dates {
			evs = append(evs, macroevent.Event{Kind: rl.kind, Source: sourceFRED, SourceRef: rl.id, Date: d, RunDay: day})
		}
		// With no date after the run day from FRED, the official dates of the hand file stand in for this kind. What
		// FRED did return, the run day's own release, is still stored.
		var official []macroevent.Event
		if !slices.ContainsFunc(dates, func(d contracts.Day) bool { return d > day }) {
			official = after(files[rl.kind], day)
			if len(official) == 0 && len(files[rl.kind]) > 0 {
				j.log.Warn("macro_events: no future date from FRED or the hand file: " + rl.kind)
			}
		}
		if len(official) == 0 || len(evs) > 0 {
			j.replace(ctx, rep, day, rl.kind, sourceFRED, evs)
		}
		if len(official) > 0 {
			j.replace(ctx, rep, day, rl.kind, sourceFile, official)
		}
	}
	for _, kind := range fileKinds {
		if wanted(kind) && len(files[kind]) > 0 {
			j.replace(ctx, rep, day, kind, sourceFile, files[kind])
		}
	}
	var text strings.Builder
	text.WriteString("macro_events ")
	text.WriteString(string(day))
	text.WriteString(": ")
	text.WriteString(strings.Join(rep.lines, "; "))
	for _, k := range rep.held {
		text.WriteString("; kept stored rows of ")
		text.WriteString(k)
		text.WriteString(": answer shorter or empty")
	}
	if len(rep.failed) > 0 {
		text.WriteString("; not fetched: ")
		text.WriteString(strings.Join(rep.failed, ", "))
	}
	j.log.Info(text.String())
	res := contracts.JobResult{Returned: rep.returned, Usable: rep.usable}
	if rep.firstErr != nil {
		res.Err = asTyped(rep.firstErr, contracts.Retryable)
	}
	return res
}

// warnRunningOut warns when the official dates of a kind end less than handMargin days after day. A kind with no
// official schedule is left alone.
func (j *job) warnRunningOut(kind string, official []macroevent.Event, day contracts.Day) {
	t, err := time.Parse(dateLayout, string(day))
	if err != nil || len(official) == 0 {
		return
	}
	limit := contracts.Day(t.AddDate(0, 0, handMargin).Format(dateLayout))
	if !slices.ContainsFunc(official, func(e macroevent.Event) bool { return e.Date >= limit }) {
		j.log.Warn(fmt.Sprintf("macro_events: hand file ends within %d days, add the next year: %s", handMargin, kind))
	}
}

// after are the events dated after day.
func after(evs []macroevent.Event, day contracts.Day) []macroevent.Event {
	var out []macroevent.Event
	for _, e := range evs {
		if e.Date > day {
			out = append(out, e)
		}
	}
	return out
}

// fileEvents are the rows of the hand-kept file by kind, with RunDay the read_day of the row and the minutes
// derived from the fomc dates.
func fileEvents(srcs []handSource) map[string][]macroevent.Event {
	out := map[string][]macroevent.Event{}
	add := func(kind string, s handSource, d contracts.Day) {
		out[kind] = append(out[kind], macroevent.Event{
			Kind: kind, Source: sourceFile, SourceRef: s.URL, Date: d, RunDay: contracts.Day(s.ReadDay),
		})
	}
	for _, s := range srcs {
		for _, d := range s.Dates {
			add(s.Kind, s, contracts.Day(d))
			if s.Kind == kindFOMC {
				add(kindMinutes, s, minutesDay(contracts.Day(d)))
			}
		}
	}
	return out
}

// asTyped wraps err as a TypedError; a TypedError found inside err keeps its own kind, else kind is used. What err
// says about an unreachable source is kept.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		kind = te.Kind()
	}
	u, ok := errors.AsType[interface {
		error
		Unreachable() bool
	}](err)
	return &typedError{kind: kind, msg: err.Error(), cause: err, unreachable: ok && u.Unreachable()}
}
