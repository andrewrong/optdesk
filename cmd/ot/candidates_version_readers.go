package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionevidence"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/optionday"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// The recording readers of a page build (candidates_version.go). Each wraps the one read the page makes of its reader;
// the other methods pass through.

// candidateResolvers are the readers of a build that keep what they looked up (instrument ids, calendar rows). A replay
// uses new ones, as a build does, or it would not see a change of those.
type candidateResolvers struct {
	price    func(context.Context, string) (shared.CurrentPrice, bool, error)
	closes   func(context.Context, []string, contracts.Day) ([]compute.NoticeClose, error)
	calendar option_candidates_page.SessionCalendar
}

func newCandidateResolvers(a *app, rd siteReaders, now func() time.Time) candidateResolvers {
	r := candidateResolvers{price: currentPriceFunc(sitePrice(a, rd, now)), calendar: siteCandidateCalendar(a, rd)}
	if c := noticeCloses(a, rd); c != nil {
		r.closes = c.Closes
	}
	return r
}

type replayKey struct{}

// replayScope holds the resolvers of one replay, made at their first use. A replay is sequential.
type replayScope struct{ made *candidateResolvers }

// replayed returns the resolvers of the replay of ctx; false during a build.
func replayed(ctx context.Context, anew func() candidateResolvers) (candidateResolvers, bool) {
	s, ok := ctx.Value(replayKey{}).(*replayScope)
	if !ok {
		return candidateResolvers{}, false
	}
	if s.made == nil {
		r := anew()
		s.made = &r
	}
	return *s.made, true
}

// watch replaces the readers of cfg with recording ones; anew makes the resolvers of a replay.
func (l *readLog) watch(cfg *option_candidates_page.Config, days optionday.DayReader, terms store.OptionTermsReader, cache *chainCache,
	anew func() candidateResolvers) {
	l.wired = true
	if cfg.Candidates != nil {
		cfg.Candidates = loggedCandidates{cfg.Candidates, l}
	}
	if cfg.CandCur != nil {
		cfg.CandCur = loggedCandCur{cfg.CandCur, l}
	}
	if cfg.Names != nil {
		cfg.Names = loggedNames{cfg.Names, l}
	}
	if cfg.Readings != nil {
		cfg.Readings = loggedReadings{cfg.Readings, l}
	}
	if cfg.FX != nil {
		cfg.FX = loggedFX{cfg.FX, l}
	}
	if cfg.Account != nil {
		cfg.Account = loggedAccount{cfg.Account, l}
	}
	if cfg.Owner != nil {
		cfg.Owner = loggedOwner{cfg.Owner, l}
	}
	if cfg.Valuation != nil {
		cfg.Valuation = loggedValuation{cfg.Valuation, l}
	}
	if cfg.Marks != nil {
		cfg.Marks = loggedMarks{cfg.Marks, l}
	}
	if cfg.Calendar != nil {
		cfg.Calendar = loggedSessions{cfg.Calendar, l, anew}
	}
	cfg.Closes = l.closes(cfg.Closes, anew)
	cfg.CurrentPrice = l.currentPrice(cfg.CurrentPrice, anew)
	if days != nil {
		cfg.ATMFor = newATMFor(&loggedDays{DayReader: days, log: l, cached: cache != nil}, terms, optionevidence.NewATMPicker(), cache)
	}
}

type loggedCandidates struct {
	store.CandidateReader
	log *readLog
}

func (r loggedCandidates) Candidates(ctx context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	return observe(ctx, r.log, fmt.Sprint("candidates ", day, kind), func(ctx context.Context) ([]store.Candidate, error) {
		return r.CandidateReader.Candidates(ctx, day, kind)
	})
}

type loggedCandCur struct {
	candidatecur.Reader
	log *readLog
}

func (r loggedCandCur) CandidatesIn(ctx context.Context, day contracts.Day, kind, currency string) ([]candidatecur.Row, error) {
	return observe(ctx, r.log, fmt.Sprint("candidates in ", day, kind, currency), func(ctx context.Context) ([]candidatecur.Row, error) {
		return r.Reader.CandidatesIn(ctx, day, kind, currency)
	})
}

type loggedNames struct {
	store.InstrumentNameReader
	log *readLog
}

func (r loggedNames) InstrumentNames(ctx context.Context, ids []int64) ([]store.InstrumentName, error) {
	ids = slices.Clone(ids)
	return observe(ctx, r.log, fmt.Sprint("names ", ids), func(ctx context.Context) ([]store.InstrumentName, error) {
		return r.InstrumentNameReader.InstrumentNames(ctx, ids)
	})
}

type loggedReadings struct {
	store.ReadingViewReader
	log *readLog
}

func (r loggedReadings) WinnerReadings(ctx context.Context, name, subjectKind, subject string,
	from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	return observe(ctx, r.log, fmt.Sprintf("readings %q %q %q %s %s", name, subjectKind, subject, from, to),
		func(ctx context.Context) ([]contracts.ReadingRecord, error) {
			return r.ReadingViewReader.WinnerReadings(ctx, name, subjectKind, subject, from, to)
		})
}

type loggedSeries struct {
	store.SeriesReader
	log *readLog
}

func (r loggedSeries) SeriesPoints(ctx context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	return observe(ctx, r.log, fmt.Sprintf("series %q %s %s", id, from, to), func(ctx context.Context) ([]contracts.SeriesPoint, error) {
		return r.SeriesReader.SeriesPoints(ctx, id, from, to)
	})
}

type loggedFX struct {
	bar.FxRateReader
	log *readLog
}

type latestFX struct {
	Rate  contracts.FxRate
	Found bool
}

func (r loggedFX) LatestFxRate(ctx context.Context, pair string, asOf contracts.Day) (contracts.FxRate, bool, error) {
	got, err := observe(ctx, r.log, fmt.Sprint("fx ", pair, asOf), func(ctx context.Context) (latestFX, error) {
		rate, found, err := r.FxRateReader.LatestFxRate(ctx, pair, asOf)
		return latestFX{rate, found}, err
	})
	return got.Rate, got.Found, err
}

type loggedAccount struct {
	store.AccountReader
	log *readLog
}

func (r loggedAccount) Positions(ctx context.Context, alias, day string) ([]store.Position, error) {
	return observe(ctx, r.log, fmt.Sprintf("positions %q %s", alias, day), func(ctx context.Context) ([]store.Position, error) {
		return r.AccountReader.Positions(ctx, alias, day)
	})
}

func (r loggedAccount) Values(ctx context.Context, alias, day string) ([]store.AccountValue, error) {
	return observe(ctx, r.log, fmt.Sprintf("values %q %s", alias, day), func(ctx context.Context) ([]store.AccountValue, error) {
		return r.AccountReader.Values(ctx, alias, day)
	})
}

type loggedOwner struct {
	ownerset.Reader
	log *readLog
}

// Params reads the parameters in force at the time of the build; a replay reads those in force at its own time.
func (r loggedOwner) Params(ctx context.Context, built time.Time) ([]ownerset.Param, error) {
	return observe(ctx, r.log, "owner params", func(ctx context.Context) ([]ownerset.Param, error) {
		at := built
		if _, ok := ctx.Value(replayKey{}).(*replayScope); ok {
			at = r.log.now().UTC()
		}
		return r.Reader.Params(ctx, at)
	})
}

type loggedValuation struct {
	valuation.Reader
	log *readLog
}

func (r loggedValuation) Current(ctx context.Context) (valuation.State, error) {
	return observe(ctx, r.log, "valuation", r.Reader.Current)
}

type loggedMarks struct {
	mark.Reader
	log *readLog
}

func (r loggedMarks) Marks(ctx context.Context, alias, day string) ([]mark.PositionMark, error) {
	return observe(ctx, r.log, fmt.Sprintf("marks %q %s", alias, day), func(ctx context.Context) ([]mark.PositionMark, error) {
		return r.Reader.Marks(ctx, alias, day)
	})
}

type loggedSessions struct {
	option_candidates_page.SessionCalendar
	log  *readLog
	anew func() candidateResolvers
}

// sessionAt is a session and whether its rows are expected: at the time of the build, or of the replay.
type sessionAt struct {
	Session  option_candidates_page.Session
	Expected bool
}

func (r loggedSessions) Session(ctx context.Context, id string, day contracts.Day) (option_candidates_page.Session, error) {
	got, err := observe(ctx, r.log, fmt.Sprint("session ", id, day), func(ctx context.Context) (sessionAt, error) {
		calendar, at := r.SessionCalendar, r.log.builtAt
		if again, ok := replayed(ctx, r.anew); ok {
			calendar, at = again.calendar, r.log.now()
		}
		s, err := calendar.Session(ctx, id, day)
		return sessionAt{s, s.IsSession && !at.Before(s.OpenAt.Add(candidateRunAfterOpen))}, err
	})
	return got.Session, err
}

func (l *readLog) closes(read func(context.Context, []string, contracts.Day) ([]compute.NoticeClose, error),
	anew func() candidateResolvers) func(context.Context, []string, contracts.Day) ([]compute.NoticeClose, error) {
	if read == nil {
		return nil
	}
	return func(ctx context.Context, symbols []string, day contracts.Day) ([]compute.NoticeClose, error) {
		symbols = slices.Clone(symbols)
		return observe(ctx, l, fmt.Sprintf("closes %q %s", symbols, day), func(ctx context.Context) ([]compute.NoticeClose, error) {
			if again, ok := replayed(ctx, anew); ok {
				return again.closes(ctx, symbols, day)
			}
			return read(ctx, symbols, day)
		})
	}
}

type cachedPrice struct {
	Price shared.CurrentPrice
	Found bool
}

// currentPrice records the price with its stale mark, so a price that goes stale changes the version.
func (l *readLog) currentPrice(read func(context.Context, string) (shared.CurrentPrice, bool, error),
	anew func() candidateResolvers) func(context.Context, string) (shared.CurrentPrice, bool, error) {
	if read == nil {
		return nil
	}
	return func(ctx context.Context, symbol string) (shared.CurrentPrice, bool, error) {
		got, err := observe(ctx, l, fmt.Sprintf("price %q", symbol), func(ctx context.Context) (cachedPrice, error) {
			current := read
			if again, ok := replayed(ctx, anew); ok {
				current = again.price
			}
			p, found, err := current(ctx, symbol)
			return cachedPrice{p, found}, err
		})
		return got.Price, got.Found, err
	}
}

// loggedDays is the day reader of a recorded build: the chain marks stand for the chains. A chain that no mark covers
// leaves the build without a version.
type loggedDays struct {
	optionday.DayReader
	log    *readLog
	cached bool
	marks  map[int64]map[contracts.Day]string
}

func (d *loggedDays) ChainMarks(ctx context.Context) (map[int64]map[contracts.Day]string, error) {
	m, ok := d.DayReader.(chainMarker)
	if !ok {
		err := errors.New("the day reader has no chain marks")
		d.log.fail(err)
		return nil, err
	}
	marks, err := observe(ctx, d.log, "chain marks", m.ChainMarks)
	d.marks = marks
	return marks, err
}

// ChainDay is called under the lock of the ATM function, after ChainMarks.
func (d *loggedDays) ChainDay(ctx context.Context, underlying int64, day contracts.Day) ([]optionday.Day, error) {
	if !d.cached || d.marks == nil || markOf(d.marks, chainKey{int(underlying), day}) == "" {
		d.log.fail(fmt.Errorf("no mark covers the chain of %d on %s", underlying, day))
	}
	return d.DayReader.ChainDay(ctx, underlying, day)
}

type loggedRequests struct {
	jobrequest.Reader
	log *readLog
}

// Recent keeps the re-capture requests, the only ones the page shows.
func (r loggedRequests) Recent(ctx context.Context, limit int) ([]jobrequest.Row, error) {
	return observe(ctx, r.log, fmt.Sprint("requests ", limit), func(ctx context.Context) ([]jobrequest.Row, error) {
		rows, err := r.Reader.Recent(ctx, limit)
		var shown []jobrequest.Row
		for _, row := range rows {
			if _, ok := recaptureMarketOf(row.Request.JobID); ok {
				shown = append(shown, row)
			}
		}
		return shown, err
	})
}

type loggedPlan struct {
	openquote.OptionOpenPlanStore
	log *readLog
}

func (r loggedPlan) Plan(ctx context.Context, day contracts.Day, slot string, ids ...int64) ([]contracts.OptionOpenItem, error) {
	ids = slices.Clone(ids)
	return observe(ctx, r.log, fmt.Sprint("plan ", day, slot, ids), func(ctx context.Context) ([]contracts.OptionOpenItem, error) {
		return r.OptionOpenPlanStore.Plan(ctx, day, slot, ids...)
	})
}

type loggedOpen struct {
	openquote.OptionOpenReader
	log *readLog
}

func (r loggedOpen) OptionOpen(ctx context.Context, day contracts.Day) ([]contracts.OptionOpen, error) {
	return observe(ctx, r.log, fmt.Sprint("open rows ", day), func(ctx context.Context) ([]contracts.OptionOpen, error) {
		return r.OptionOpenReader.OptionOpen(ctx, day)
	})
}

type loggedRuns struct {
	runview.Reader
	log *readLog
}

// RunsOn keeps the running pulls, the only runs the scan progress reads.
func (r loggedRuns) RunsOn(ctx context.Context, day contracts.Day) ([]runview.Row, error) {
	return observe(ctx, r.log, fmt.Sprint("runs ", day), func(ctx context.Context) ([]runview.Row, error) {
		rows, err := r.Reader.RunsOn(ctx, day)
		var pulls []runview.Row
		for _, row := range rows {
			pull := row.Dataset == optionopen.PullDatasetID || row.Dataset == optionopen.PullDatasetIDJP
			if pull && row.Status == runningStatus {
				pulls = append(pulls, runview.Row{Dataset: row.Dataset, Status: row.Status})
			}
		}
		return pulls, err
	})
}
