package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/ruleparam"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/pages/candidate_text"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

func init() {
	register("candidates", candidatesCmd)
	// option_candidates is held when its line is missing; candidatesOff is the one source of that reason, so it
	// gives no startOff.
	registerJob(jobFamily{
		id: jobOptionCandidates, order: 110,
		build: func(ctx context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
			j, err := a.candidateJob(ctx, jc.cfg, jc.f, jc.extra)
			if j == nil || err != nil {
				return nil, "", err
			}
			return j, jc.cfg.candidatesOff(), nil
		},
	})
}

const (
	jobOptionCandidates = "option_candidates"

	// reasonNoCandidateDSN is the line logged when option_candidates is left out; it names the key, never a value.
	reasonNoCandidateDSN = store.DSNEnvCandidate + " is not set"

	// jpOnPage is printed after the symbol of each JP name of the stored list: its yen rows are on the page, not in this USD text.
	jpOnPage = "see the Japan group of the candidates page"
)

// candidateRW is the candidate store as the job writes it: the writer and the close of the connections.
type candidateRW interface {
	store.CandidateWriter
	io.Closer
}

// openCandidateRWFunc opens the candidate store with the line OT_PG_DSN_CANDIDATE (internal/store/candidate.Open).
type openCandidateRWFunc func(ctx context.Context, dsn string) (candidateRW, error)

// noCandidateWriter stands in for the candidate store when OT_PG_DSN_CANDIDATE is empty: the job is left out, so
// it is never called.
type noCandidateWriter struct{}

func (noCandidateWriter) InsertCandidates(context.Context, []store.Candidate) (int, error) {
	return 0, errors.New(reasonNoCandidateDSN)
}

// candidatesOff is the reason option_candidates is left out, or "" when it runs.
func (c runOnceConfig) candidatesOff() string {
	if c.candidateDSN == "" {
		return reasonNoCandidateDSN
	}
	return ""
}

// optionCandidates builds option_candidates over the stores of the factory.
func (f jobFactory) optionCandidates() (contracts.Job, error) {
	st := optioncandidates.CandidateStores{
		OptionEod: f.compute.OptionEod, Catalog: f.compute.Catalog, Terms: f.compute.Terms, Names: f.compute.Names,
		Series: f.compute.Series, Earnings: f.earnRd, Accounts: f.accounts, Aliases: f.candAliases, Candidates: f.candidates,
		SessionDays: f.compute.SessionDays, Open: f.candOpen, Exclusions: f.candExcl,
		Strategy: f.shadow.strategy, Results: f.shadow.results, Overrides: f.overrides,
	}
	return f.listed(groupOptions, func(entries []jobs.WatchEntry) (contracts.Job, error) {
		j, err := f.d.newOptionCandidates(st, f.d.newCandidateRule(), entries, f.clk)
		if err != nil {
			return nil, fmt.Errorf("build option_candidates job failed: %w", err)
		}
		return f.withSettingsVersion(j)
	})
}

// withSettingsVersion stamps the settings version of the run on the rows of j; without an owner settings reader the
// job is returned as it is.
func (f jobFactory) withSettingsVersion(j contracts.Job) (contracts.Job, error) {
	if f.settingsVer == nil {
		return j, nil
	}
	stamped, err := optioncandidates.WithSettingsVersion(j, f.settingsVer)
	if err != nil {
		return nil, fmt.Errorf("wire settings version: %w", err)
	}
	return stamped, nil
}

// candidateJob opens the candidate store and the account reader, sets them on f and builds option_candidates.
// It is nil only for a deps without newOptionCandidates. With an empty OT_PG_DSN_CANDIDATE the job is built over
// the stand-in writer and left out by the caller. What it opens goes to extra.
func (a *app) candidateJob(ctx context.Context, cfg runOnceConfig, f *jobFactory, extra *closerSet) (contracts.Job, error) {
	if f.d.newOptionCandidates == nil {
		return nil, nil
	}
	if cfg.eventsDSN != "" {
		f.earnRd = f.events
	}
	f.candidates = noCandidateWriter{}
	if cfg.candidatesOff() == "" {
		w, err := f.d.openCandidateRW(ctx, cfg.candidateDSN)
		if err != nil {
			return nil, causef(err, "open candidate store with %s failed", store.DSNEnvCandidate)
		}
		extra.addCloser(w)
		f.candidates = a.guardedCandidates(ctx, w)
		sh, err := f.shadowOf(ctx, cfg.candidateDSN, extra)
		if err != nil {
			return nil, err
		}
		if g, ok := f.candidates.(*candidateGuard); ok && sh.results != nil {
			sh.results = newGuardedResults(sh.results, g)
		}
		f.shadow = sh
		if cfg.accountDSN != "" && f.d.openAccount != nil {
			acct, err := f.d.openAccount(ctx, cfg.accountDSN)
			if err != nil {
				return nil, causef(err, "open account store with %s failed", store.DSNEnvAccount)
			}
			extra.addCloser(acct)
			f.accounts = acct
			a.candidateAliases(f)
		}
	}
	a.candidateOpen(ctx, cfg, f, extra)
	a.candidateExclusion(ctx, cfg, f, extra)
	a.candidateDelta(ctx, f, extra)
	return f.optionCandidates()
}

// candidateExclusion sets f.candExcl from the exclusion reader on the pages line (OT_PG_DSN_PAGES). No line, no opener
// or a store that cannot be opened leaves it nil (no capture is excluded); the last logs one warning without the DSN.
func (a *app) candidateExclusion(ctx context.Context, cfg runOnceConfig, f *jobFactory, extra *closerSet) {
	if cfg.pagesDSN == "" || f.d.openCaptureExclusion == nil {
		return
	}
	s, err := f.d.openCaptureExclusion(ctx, cfg.pagesDSN)
	if err != nil || s == nil {
		a.log.Warn("capture exclusion reader off", "component", "ot", "job", jobOptionCandidates, "status",
			"degraded: open the capture exclusion reader with "+store.DSNEnvPages+" failed", "err", causeText(err))
		return
	}
	extra.addCloser(s)
	f.candExcl = s
}

// candidateOpen sets f.candOpen from the option open store (OT_PG_DSN_OPTION_OPEN). No line, no opener or a store
// that cannot be opened leaves it nil (the job reads option_eod only); the last logs one warning without the DSN.
func (a *app) candidateOpen(ctx context.Context, cfg runOnceConfig, f *jobFactory, extra *closerSet) {
	if cfg.openDSN == "" || f.d.openOptionOpen == nil {
		return
	}
	s, err := f.d.openOptionOpen(ctx, cfg.openDSN)
	if err != nil || s == nil {
		a.log.Warn("option open reader off", "component", "ot", "job", jobOptionCandidates, "status",
			"degraded: open the option open store with "+openquote.DSNEnvOptionOpen+" failed", "err", causeText(err))
		return
	}
	extra.addCloser(s)
	f.candOpen = s
}

// candidateAliases sets f.candAliases from the book of accounts.toml (f.book, set by the wiring); a factory
// without a book leaves the list nil: the job then reads no account.
func (a *app) candidateAliases(f *jobFactory) {
	f.candAliases = withoutStatement(f.book, f.bookAliases())
}

// candidatesCmd is `ot candidates [--day DAY] [--all]`: it opens the candidate store with OT_PG_DSN_PAGES (role ot_ro_pages, the view rd.option_candidate_r1),
// prints candidate_text.Format of the short_put rows of the day, then one line per active JP name of the stored list.
// The text goes to standard output only.
func candidatesCmd(a *app, args []string) error {
	fs := flag.NewFlagSet("candidates", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dayFlag := fs.String("day", "", "day YYYY-MM-DD (default: today in "+marketZone+")")
	all := fs.Bool("all", false, "also list the blocked and unknown rows with their reasons")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if a.profile.Name == "demo" {
		return errors.New("candidates needs a real profile; the demo profile opens no store")
	}
	env, err := a.envFile()
	if err != nil {
		return err
	}
	dsn := env[pagesDSNName]
	if dsn == "" {
		return errors.New(pagesDSNName + " is not set")
	}
	ctx := context.Background()
	day, err := dayOrDefault(a.deps.newClock(), *dayFlag)
	if err != nil {
		return err
	}
	s, err := a.deps.openCandidate(ctx, dsn)
	if err != nil {
		return causefDSN(err, dsn, "open candidate store with %s failed", pagesDSNName)
	}
	defer func() { _ = s.Close() }()
	rows, err := s.Candidates(ctx, day, string(compute.KindShortPut))
	if err != nil {
		return causefDSN(err, dsn, "read candidates failed")
	}
	_, _ = fmt.Fprintln(a.stdout, candidate_text.Format(rows, *all))
	jp, err := jpListed(ctx, a, dsn)
	if err != nil {
		return err
	}
	for _, sym := range jp {
		_, _ = fmt.Fprintf(a.stdout, "%s: %s\n", sym, jpOnPage)
	}
	return nil
}

// jpListed is the symbol of each active JP name of the stored list (read with the pages line), in key order. A deps
// without the opener gives none.
func jpListed(ctx context.Context, a *app, dsn string) ([]string, error) {
	if a.deps.openUnderlying == nil {
		return nil, nil
	}
	st, err := a.deps.openUnderlying(ctx, dsn)
	if err != nil {
		return nil, causefDSN(err, dsn, "open underlying list with %s failed", pagesDSNName)
	}
	defer func() { _ = st.Close() }()
	rows, err := st.Current(ctx)
	if err != nil {
		return nil, causefDSN(err, dsn, "read underlying list failed")
	}
	var out []string
	for _, r := range rows {
		if r.Market == "JP" && r.Status == underlying.StatusActive {
			out = append(out, r.Symbol)
		}
	}
	return out, nil
}

// candidateDelta sets f.overrides and f.settingsVer from the owner settings (the pages DSN line). No reader leaves
// both nil: the jobs then run on their job.toml params and write no settings version. The values of a run come from
// the same instant as its version (the job passes its pinned instant to both). A stored set that breaks a
// combination rule of the registry is refused, so the job falls back to job.toml and logs degraded.
func (a *app) candidateDelta(ctx context.Context, f *jobFactory, extra *closerSet) {
	owner, _ := openMacroOwner(ctx, a)
	if owner == nil {
		return
	}
	extra.addCloser(owner)
	f.settingsVer = owner.Version
	f.overrides = ownerOverrides(owner)
}

// ownerOverrides answers the owner's values of one scope (min_dte, max_dte, max_spread, put_delta_max) in force at an
// instant, resolved against the registry the way the job runs them.
func ownerOverrides(owner ownerset.Reader) optioncandidates.ParamOverridesFunc {
	return func(ctx context.Context, at time.Time, scope string) (map[string]string, error) {
		params, err := owner.Params(ctx, at)
		if err != nil {
			return nil, fmt.Errorf("read owner settings: %w", err)
		}
		stored := make(map[string]string, len(params))
		for _, p := range params {
			stored[p.Key] = p.Value
		}
		reg := ruleparam.New()
		resolved := reg.Resolve(stored)
		if err := reg.Validate(resolved); err != nil {
			return nil, fmt.Errorf("owner settings: %w", err)
		}
		out := map[string]string{}
		for _, name := range []string{"min_dte", "max_dte", "max_spread", "put_delta_max"} {
			out[name] = resolved[scope+"."+name]
		}
		return out, nil
	}
}

// guardedCandidates puts the carry-over guard in front of the candidate writer, so the scheduled runs, the backfill
// and the JP job, which all write through f.candidates, are compared with the effective run of the day. A store that
// cannot be read by currency is written as it is, with one warning. The alert needs the sender and the alerts line;
// without them the guard still keeps the rows and says nothing.
func (a *app) guardedCandidates(ctx context.Context, w candidateRW) store.CandidateWriter {
	rd, ok := w.(candidatecur.Reader)
	if !ok {
		a.log.Warn("candidate guard off", "component", "ot", "job", jobOptionCandidates, "status", "degraded: the candidate store cannot be read by currency")
		return w
	}
	return newCandidateGuard(w, rd, defaultGuardThresholds(), a.rejectNotifier(ctx))
}

// rejectNotifier is the alerter over the telegram sender and the sent-mark store, nil when either is not configured.
func (a *app) rejectNotifier(ctx context.Context) rejectNotifier {
	if a.deps.newTelegramSender == nil || a.deps.openSent == nil {
		return nil
	}
	sender, err := telegramSender(a)
	if err != nil {
		a.log.Warn("candidate reject alert off", "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
		return nil
	}
	dsn, err := alertsDSN(a)
	if err != nil {
		a.log.Warn("candidate reject alert off", "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
		return nil
	}
	return lazySentAlerter{open: func() (store.SentStore, error) { return openSent(ctx, a, dsn) }, sender: sender, log: a.log}
}
