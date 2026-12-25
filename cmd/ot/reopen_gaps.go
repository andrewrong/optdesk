package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// Design: docs/design/data-completeness.md Decision 7 and the migration order (FRED first).

func init() { register("reopen-gaps", reopenGaps) }

// fredJobID is the job that fills the FRED contracts.
const fredJobID = "fred_series"

// seedRaw copies the valued points the series store already holds into the observation store as raw rows of their
// source, so the gap function sees them. A point with no value (a no_value, void or rejected one, however the old
// ledger marked its key) is not copied: its key stays a gap. It is idempotent: a row written twice is one row.
func seedRaw(
	ctx context.Context, rd store.SeriesReader, obs observation.Store, cs []completeness.Contract,
	asOf completeness.ObservationDay, now time.Time,
) (int, error) {
	n := 0
	for _, c := range cs {
		for _, s := range c.Expected.Subjects {
			pts, err := rd.SeriesPoints(ctx, s.ID, contracts.Day(c.Expected.Start), contracts.Day(asOf))
			if err != nil {
				return n, fmt.Errorf("read series %s: %w", s.ID, err)
			}
			var rows []completeness.Stored
			for _, p := range pts {
				if p.Value == nil || p.Status != "present" {
					continue
				}
				at := p.PublishedAt
				if at.IsZero() {
					at = now
				}
				src := completeness.Source(p.Source)
				if src == "" {
					src = "fred"
				}
				rows = append(rows, completeness.Stored{
					Key:    completeness.Key{Dataset: c.Dataset, Subject: s.ID, Day: completeness.ObservationDay(p.ObservationDate.Format(dayLayout))},
					Source: src, FetchedAt: at, Status: completeness.StatusOK, Value: strconv.FormatFloat(*p.Value, 'g', -1, 64),
				})
			}
			if err := obs.WriteRaw(ctx, rows); err != nil {
				return n, fmt.Errorf("write raw %s: %w", s.ID, err)
			}
			n += len(rows)
		}
	}
	return n, nil
}

// gapRequests is the requests that fill every requestable gap of the contracts at asOf, whatever the old ledger says
// about the key: one request of the job for the newest gap day of each series (a run fetches from the series' oldest
// gap up to that day), naming the series whose newest gap it is. The same gaps give the same requests, and a request already queued is answered "existing".
func gapRequests(ctx context.Context, obs observation.Store, cs []completeness.Contract, asOf completeness.ObservationDay) ([]jobrequest.Request, error) {
	newest := map[string]completeness.ObservationDay{}
	for _, c := range cs {
		stored, err := obs.View(ctx, c.Dataset, "", c.Expected.Start, asOf)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", c.Dataset, err)
		}
		for _, g := range completeness.Gaps(c, asOf, stored) {
			if g.Requestable() && g.Key.Day > newest[g.Key.Subject] {
				newest[g.Key.Subject] = g.Key.Day
			}
		}
	}
	days := map[completeness.ObservationDay][]string{}
	for subject, d := range newest {
		days[d] = append(days[d], subject)
	}
	var out []jobrequest.Request
	for d, subjects := range days {
		slices.Sort(subjects)
		out = append(out, jobrequest.Request{JobID: fredJobID, Day: string(d), Force: true, Subjects: subjects})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}

// reopenGaps is the one-time, repeatable command that reopens every FRED gap the store has: it copies the stored
// values into the observation store, finds the gaps by the contracts and posts one request per newest gap day.
func reopenGaps(a *app, args []string) error {
	fs := flag.NewFlagSet("reopen-gaps", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dry := fs.Bool("dry-run", false, "print the requests without posting them")
	var ef enqueueFlags
	ef.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("reopen-gaps needs a real profile; the demo profile opens no store")
	}
	cs, err := fredContracts()
	if err != nil {
		return err
	}
	env, err := a.envFile()
	if err != nil {
		return err
	}
	ctx := context.Background()
	clk := a.deps.newClock()
	day, err := dayOrDefault(clk, "")
	if err != nil {
		return err
	}
	reqs, err := seedAndRequest(ctx, a, env, cs, completeness.ObservationDay(day), clk.Now())
	if err != nil {
		return err
	}
	for _, r := range reqs {
		if _, err := fmt.Fprintf(a.stdout, "gap job=%s day=%s\n", r.JobID, r.Day); err != nil {
			return err
		}
	}
	if *dry {
		return nil
	}
	return enqueue(ctx, a, "reopen-gaps", reqs, ef)
}

func seedAndRequest(
	ctx context.Context, a *app, env map[string]string, cs []completeness.Contract,
	asOf completeness.ObservationDay, now time.Time,
) ([]jobrequest.Request, error) {
	serDSN, runDSN := env[store.DSNEnvSeriesFred], env[store.DSNEnvRunner]
	for _, l := range []struct{ name, v string }{{store.DSNEnvSeriesFred, serDSN}, {store.DSNEnvRunner, runDSN}} {
		if l.v == "" {
			return nil, fmt.Errorf("%s is missing in .env", l.name)
		}
	}
	ser, err := a.deps.openSeries(ctx, serDSN)
	if err != nil {
		return nil, causefDSN(err, serDSN, "open series store with %s failed", store.DSNEnvSeriesFred)
	}
	defer func() { _ = ser.Close() }()
	obs, err := openObservation(ctx, runDSN)
	if err != nil {
		return nil, causefDSN(err, runDSN, "open observation store with %s failed", store.DSNEnvRunner)
	}
	defer func() { _ = obs.Close() }()
	if _, err := seedRaw(ctx, ser, obs, cs, asOf, now); err != nil {
		return nil, err
	}
	return gapRequests(ctx, obs, cs, asOf)
}
