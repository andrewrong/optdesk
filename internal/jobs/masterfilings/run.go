package masterfilings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

// firstPeriod is the earliest report period that is fetched (2023Q4).
const firstPeriod = contracts.Day("2023-12-31")

var _ NewMasterFilingsFunc = New

type job struct {
	m     manifest
	src   sources.ThirteenFSource
	st    Store
	log   *slog.Logger
	links map[string]Link // by subject
}

type typedError struct {
	kind contracts.ErrorKind
	err  error
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }

// asTyped returns err unchanged when it is a TypedError, else wraps it with kind.
func asTyped(err error, kind contracts.ErrorKind) contracts.TypedError {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return te
	}
	return &typedError{kind: kind, err: err}
}

// New builds the job from the embedded job.toml and the managers.
func New(src sources.ThirteenFSource, st Store, managers []Manager, clk clock.Clock, log *slog.Logger) (contracts.Job, error) {
	if src == nil || st == nil || clk == nil || len(managers) == 0 {
		return nil, errors.New("master_filings: source, store, managers and clock are required")
	}
	m, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	j := &job{m: m, src: src, st: st, log: log, links: map[string]Link{}}
	for _, mg := range managers {
		for _, l := range mg.Chain {
			j.links[subject(l.CIK)] = l
		}
	}
	return j, nil
}

// Run saves, for the CIK of every key, the listed filings that are not saved yet. A CIK that fails does not stop the
// others and keeps what it saved; the next run goes on from what is missing. The error names every failed key and is
// retryable when one of the failures is.
func (j *job) Run(ctx context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var res contracts.JobResult
	var errs []error
	kind := contracts.Permanent
	for _, k := range keys {
		err := j.carryKey(ctx, k.SubjectKey, &res)
		if err == nil {
			continue
		}
		if asTyped(err, contracts.Permanent).Kind() == contracts.Retryable {
			kind = contracts.Retryable
		}
		errs = append(errs, fmt.Errorf("%s: %w", k.SubjectKey, err))
		j.log.WarnContext(ctx, "master filings of a CIK failed", "job", j.m.ID, "subject", k.SubjectKey, "err", err.Error())
	}
	if len(errs) > 0 {
		res.Err = &typedError{kind: kind, err: fmt.Errorf("master_filings: %w", errors.Join(errs...))}
	}
	return res
}

func (j *job) carryKey(ctx context.Context, key string, res *contracts.JobResult) error {
	l, ok := j.links[key]
	if !ok {
		return errors.New("unknown key")
	}
	return j.carry(ctx, l, res)
}

// carry saves the filings of one CIK that are in the periods of the link, oldest filing day first. A filing that cannot
// be fetched does not stop the others, and the error names every such filing. A failure to list or to save, or a filer
// of another name, stops at once.
func (j *job) carry(ctx context.Context, l Link, res *contracts.JobResult) error {
	all, err := j.src.ListFilings(ctx, l.CIK)
	if err != nil {
		return fmt.Errorf("list filings: %w", err)
	}
	var wanted []sources.ThirteenFFiling
	for _, f := range all {
		if f.Period >= firstPeriod && (l.From == "" || f.Period >= l.From) && (l.To == "" || f.Period <= l.To) {
			wanted = append(wanted, f)
		}
	}
	slices.SortStableFunc(wanted, func(a, b sources.ThirteenFFiling) int {
		return cmp.Or(cmp.Compare(a.FilingDate, b.FilingDate), a.AcceptedAt.Compare(b.AcceptedAt))
	})
	have, err := j.st.Filings(ctx, l.CIK, firstPeriod)
	if err != nil {
		return fmt.Errorf("read saved filings: %w", asTyped(err, contracts.Retryable))
	}
	saved := make(map[string]bool, len(have))
	for _, f := range have {
		saved[f.Accession] = true
	}
	res.Returned += len(wanted)
	added := 0
	defer func() {
		j.log.InfoContext(ctx, "master filings of a CIK", "job", j.m.ID, "cik", l.CIK, "listed", len(all), "new", added,
			"skipped", len(all)-added)
	}()
	var failed []error
	for _, f := range wanted {
		if saved[f.Accession] {
			res.Usable++
			continue
		}
		doc, err := j.src.FetchFiling(ctx, l.CIK, f.Accession)
		if err != nil {
			failed = append(failed, fmt.Errorf("fetch %s: %w", f.Accession, err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		// A mistyped CIK must not put someone else's holdings in the store.
		if !strings.Contains(strings.ToUpper(doc.Cover.ManagerName), strings.ToUpper(l.NameMatch)) {
			return joinFailed(append(failed,
				fmt.Errorf("filing %s: the filer %q does not hold %q", f.Accession, doc.Cover.ManagerName, l.NameMatch)))
		}
		if doc.Note != "" {
			j.log.WarnContext(ctx, "part of a 13F filing was dropped", "job", j.m.ID, "cik", l.CIK, "accession", f.Accession,
				"note", doc.Note)
		}
		if _, err := j.st.SaveFiling(ctx, document(l.CIK, f, doc)); err != nil {
			return joinFailed(append(failed, fmt.Errorf("save %s: %w", f.Accession, asTyped(err, contracts.Retryable))))
		}
		added++
		res.Usable++
	}
	return joinFailed(failed)
}

// joinFailed joins the failures of one CIK; the result is retryable when one of them is, and nil when there is none.
func joinFailed(failed []error) error {
	err := errors.Join(failed...)
	for _, e := range failed {
		if asTyped(e, contracts.Permanent).Kind() == contracts.Retryable {
			return &typedError{kind: contracts.Retryable, err: err}
		}
	}
	return err
}

// Postcondition answers true: a run without error has saved every listed filing of the key, so a day with no new
// filing is done too.
func (j *job) Postcondition(context.Context, string, string, string) (bool, error) { return true, nil }

// document is the stored form of a listed filing and what was fetched of it.
func document(cik string, f sources.ThirteenFFiling, d sources.ThirteenFDocument) thirteenf.Document {
	c := d.Cover
	out := thirteenf.Document{Filing: thirteenf.Filing{
		CIK: cik, Accession: f.Accession, Form: f.Form, Period: f.Period, FilingDate: f.FilingDate, AcceptedAt: f.AcceptedAt,
		IsAmendment: c.IsAmendment, AmendmentNo: c.AmendmentNo, AmendmentType: c.AmendmentType, ReportType: c.ReportType,
		ManagerName: c.ManagerName, TableEntryTotal: c.TableEntryTotal, TableValueTotal: c.TableValueTotal,
		FetchedAt: d.FetchedAt,
	}}
	for _, m := range c.OtherManagers {
		out.Managers = append(out.Managers, thirteenf.Manager(m))
	}
	for _, r := range d.Rows {
		out.Holdings = append(out.Holdings, thirteenf.Holding(r))
	}
	return out
}
