package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute/masterroster"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/masterfilings"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/sec"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
	"github.com/andrewrong/optdesk/internal/store/thirteenfpg"
)

const (
	// jobMasterFilings is the id of the master_filings job.
	jobMasterFilings = "master_filings"

	// extMasterFilings is the key of masterFilingsDeps in deps.ext.
	extMasterFilings = "masterfilings"

	secArchiveURL = "https://www.sec.gov"
)

// masterFilingsDeps are the constructors of the job, its 13F source and its store. A missing entry or a nil field
// leaves the job out.
type masterFilingsDeps struct {
	newSource sources.NewThirteenFFunc
	open      thirteenf.OpenFunc
	newJob    masterfilings.NewMasterFilingsFunc
}

func init() {
	extDeps[extMasterFilings] = func() any {
		return masterFilingsDeps{newSource: sec.NewThirteenF, open: thirteenfpg.Open, newJob: masterfilings.New}
	}
	registerJob(jobFamily{id: jobMasterFilings, order: 300, build: masterFilingsJob})
}

// masterFilingsJob builds the job over the embedded roster, the SEC user agent of the fundamentals job and a store
// opened with the fundamental line, closed through jc.extra. Without either line the job is left out and says why.
func masterFilingsJob(ctx context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
	md, ok := jc.f.d.ext[extMasterFilings].(masterFilingsDeps)
	if !ok || md.newSource == nil || md.open == nil || md.newJob == nil {
		return nil, "", nil
	}
	if key, reason := masterFilingsOff(jc.cfg); key != "" {
		a.log.Warn("job left out", "component", "ot", "job", jobMasterFilings, "status", reason)
		jc.notWired.record(jobMasterFilings, key)
		return nil, "", nil
	}
	managers, err := rosterManagers()
	if err != nil {
		return nil, "", fmt.Errorf("build master_filings job failed: %w", err)
	}
	src, err := md.newSource(sources.ThirteenFConfig{
		DataURL: secBaseURL, ArchiveURL: secArchiveURL, UserAgent: jc.cfg.secAgent, Clock: jc.f.clk,
	})
	if err != nil {
		return nil, "", fmt.Errorf("build 13F source failed: %w", err)
	}
	st, err := md.open(ctx, jc.cfg.factDSN)
	if err != nil {
		return nil, "", causef(err, "open filing store with %s failed", store.DSNEnvFundamental)
	}
	jc.extra.addCloser(st)
	j, err := md.newJob(src, st, managers, jc.f.clk, a.log)
	if err != nil {
		return nil, "", fmt.Errorf("build master_filings job failed: %w", err)
	}
	return j, "", nil
}

// masterFilingsOff is the name of the line the job lacks and the reason it is left out; both empty when it has all.
func masterFilingsOff(cfg runOnceConfig) (key, reason string) {
	switch {
	case cfg.factDSN == "":
		return store.DSNEnvFundamental, reasonNoFactDSN
	case cfg.secAgent == "":
		return envSECUserAgent, reasonNoSECUserAgent
	}
	return "", ""
}

// rosterManagers is the embedded roster in the form the job takes.
func rosterManagers() ([]masterfilings.Manager, error) {
	roster, err := masterroster.Roster()
	if err != nil {
		return nil, err
	}
	out := make([]masterfilings.Manager, 0, len(roster))
	for _, m := range roster {
		mg := masterfilings.Manager{Slug: m.Slug}
		for _, l := range m.Chain {
			mg.Chain = append(mg.Chain, masterfilings.Link{CIK: l.CIK, From: l.From, To: l.To, NameMatch: l.NameMatch})
		}
		out = append(out, mg)
	}
	return out, nil
}
