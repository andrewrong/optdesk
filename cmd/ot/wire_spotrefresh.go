package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// Design: docs/design/ot-wire-split.md#Decisions 2 and 7.

// spotRefreshOrderBase is the order of the first spot_refresh family; each market of job.toml takes the next ten.
// The jobs read the stored watch list, ask the broker and write obs.spot_price; they never use --live-quotes.
const spotRefreshOrderBase = 250

func init() {
	ids, err := spotrefresh.IDs()
	if err != nil {
		panic(err) // the manifest is embedded: a bad one is a build defect
	}
	for i, id := range ids {
		registerJob(jobFamily{
			id: id, order: spotRefreshOrderBase + 10*i, startOff: brokerDownOff,
			build: func(_ context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
				j, err := jc.f.spotRefresh(jc.brk, id)
				if errors.Is(err, errSpotNotWired) {
					a.log.Warn("job left out", "component", "ot", "job", id, "status", err.Error())
					return nil, "", nil
				}
				return j, "", err
			},
		})
	}
}

var errSpotNotWired = errors.New("the quote snapshot store or the underlying list is not open")

// spotLister gives the active names of the stored watch list as entries.
type spotLister struct{ r underlying.Reader }

func (l spotLister) Entries(ctx context.Context) ([]jobs.WatchEntry, error) {
	rows, err := l.r.Current(ctx)
	if err != nil {
		return nil, fmt.Errorf("read underlying list: %w", err)
	}
	var out []jobs.WatchEntry
	for _, r := range rows {
		if r.Status == underlying.StatusActive {
			out = append(out, watchEntry(r))
		}
	}
	return out, nil
}

// spotRefresh builds the spot_refresh job of id over the broker, the calendar, the instrument store, the quote
// snapshot store (its spot price upsert) and the stored list.
func (f jobFactory) spotRefresh(b broker.Broker, id string) (contracts.Job, error) {
	if f.list == nil || f.inst == nil || f.d.newSpotRefresh == nil {
		return nil, errSpotNotWired
	}
	w, _ := f.snap.(spotrefresh.Writer) // nil: the constructor refuses
	js, err := f.d.newSpotRefresh(spotrefresh.Deps{
		Broker: b, Calendar: f.cal, Resolver: f.inst, Writer: w, Lister: spotLister{f.list}, Clock: f.clk,
	})
	if err != nil && w == nil {
		return nil, errSpotNotWired
	}
	if err != nil {
		return nil, fmt.Errorf("build %s job failed: %w", id, err)
	}
	for _, j := range js {
		if j.ID() == id {
			return j, nil
		}
	}
	return nil, fmt.Errorf("build %s job failed: no such market", id)
}
