package optioncandidates

import (
	"context"
	"log/slog"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/andrewrong/optdesk/internal/strategy"
)

// CandidateStores is the stores the option_candidates job uses. Earnings, Accounts and Series may be nil: the
// gates that need them answer unknown. Catalog lists the underlyings that have a chain and the newest chain day
// of each (the job takes the id of a symbol from Names); Candidates is the one writer.
type CandidateStores struct {
	OptionEod store.OptionEodReader
	Catalog   store.OptionEodCatalog
	Terms     store.OptionTermsReader
	Names     store.InstrumentNameReader
	Series    store.SeriesReader
	Earnings  store.EarningsDateReader
	Accounts  store.AccountReader
	// Aliases lists the account labels whose newest capture the job reads, in this order; a nil list reads no account.
	Aliases     []string
	Candidates  store.CandidateWriter
	SessionDays store.SessionDayReader
	// Open reads the option_open snapshot of the day (docs/design/candidates-at-open.md Decision 1): an underlying
	// with a usable open chain takes it, every other takes the option_eod chain. Nil is the job of today.
	Open openquote.OptionOpenReader
	// Quotes reads the newest stored stock quote (obs.quote_snapshot) that gives the spot of a US candidate
	// (docs/design/candidates-spot.md). Nil keeps the chain price as the spot and writes no spot mark.
	Quotes store.QuoteSnapshotReader
	// Bars reads the stored daily close (basis trades) that is the spot when no stored quote is found, before the chain
	// price (docs/design/candidates-spot.md Decision 8). Nil keeps the chain price.
	Bars bar.PriceBarReader
	// Strategy and Results are the shadow (docs/design/strategy-framework.md Decision 6): with both set, each run also
	// evaluates the put through Strategy and inserts the rows into Results after the old insert; a failure of the
	// shadow is logged and never fails the run. Both nil is the job of today.
	Strategy strategy.Strategy
	Results  strategyresult.Writer

	// PutDeltaMax answers the owner's put_delta_max (decimal text) at an instant; the run asks once at its start and
	// passes the value to the strategy screen of the rule. Nil, an error or empty text keeps the rule's default 0.3.
	PutDeltaMax PutDeltaMaxFunc

	log *slog.Logger // the logger of the shadow; nil is slog.Default(), a test sets its own
}

// NewOptionCandidatesJobFunc is the constructor of the option_candidates job (internal/jobs/optioncandidates.New),
// anchored at session_close plus 30 minutes on XNYS. For each US stock entry of the list it evaluates
// compute.KindShortPut and writes the rows under a new run id (one UUID text per Run); a JP entry gives no row
// and the job names it through its Skipped method. The job holds no dividend reader and sends nothing.
type NewOptionCandidatesJobFunc func(CandidateStores, compute.OptionCandidates, []jobs.WatchEntry, clock.Clock) (contracts.Job, error)

// NewOptionCandidatesCallsFunc is the constructor of the option_candidates job with the dividend reader
// (internal/jobs/optioncandidates.NewWithCalls). It adds the covered-call and held-call-guard rows to the run: the
// same job, schedule, plan and Skipped as NewOptionCandidatesJobFunc, which is unchanged, and in one run the
// short_put rows, then the covered_call and held_call_guard rows of the same run id, with the next ex-date and
// the amount of the newest dividend row. A nil dividend reader is an error; a read error of it fails the run.
type NewOptionCandidatesCallsFunc func(CandidateStores, dividend.Reader, compute.OptionCandidates, []jobs.WatchEntry, clock.Clock) (contracts.Job, error)

// PutDeltaMaxFunc answers the owner's put_delta_max in force at an instant; "" means none is stored.
type PutDeltaMaxFunc func(ctx context.Context, at time.Time) (string, error)

// SettingsVersionFunc answers the version of the owner settings in force at an instant (the shape of
// ownerset.Reader.Version, so this package imports nothing of the store; docs/design/settings-form.md Decision 13).
// The option_candidates job (internal/jobs/optioncandidates.WithSettingsVersion) calls it once per run with the
// run's instant and writes the value on every row of the run; with no function or on an error the rows carry nil.
type SettingsVersionFunc func(ctx context.Context, at time.Time) (int64, error)
