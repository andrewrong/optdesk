package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/masterfilings"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

type masterFilingsRec struct {
	dsns     []string
	configs  []sources.ThirteenFConfig
	managers []masterfilings.Manager
	closed   int
}

type fakeFilingStore struct {
	thirteenf.Store
	rec *masterFilingsRec
}

func (s fakeFilingStore) Close() error { s.rec.closed++; return nil }

type fakeFilingSource struct{ sources.ThirteenFSource }

// withMasterFilingsFakes puts fakes of the source, the store and the job in the ext deps of d.
func withMasterFilingsFakes(d *deps) *masterFilingsRec {
	rec := &masterFilingsRec{}
	d.ext = map[string]any{extMasterFilings: masterFilingsDeps{
		newSource: func(c sources.ThirteenFConfig) (sources.ThirteenFSource, error) {
			rec.configs = append(rec.configs, c)
			return fakeFilingSource{}, nil
		},
		open: func(_ context.Context, dsn string) (thirteenf.Store, error) {
			rec.dsns = append(rec.dsns, dsn)
			return fakeFilingStore{rec: rec}, nil
		},
		newJob: func(_ sources.ThirteenFSource, _ masterfilings.Store, m []masterfilings.Manager, _ clock.Clock,
			_ *slog.Logger) (contracts.Job, error) {
			rec.managers = m
			return namedJob{id: jobMasterFilings}, nil
		},
	}}
	return rec
}

// covers: A7
func TestMasterFilingsJobWired(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv+"OT_PG_DSN_FUNDAMENTAL=fund-dsn\nSEC_USER_AGENT=agent mail\n")
	rec := withMasterFilingsFakes(&r.a.deps)
	if err := runWired(r.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	if got := jobIDs(r.jobs); !slices.Contains(got, "master_filings") {
		t.Fatalf("jobs %v", got)
	}
	if !slices.ContainsFunc(jobTable, func(row jobRow) bool { return row.ID == "master_filings" }) {
		t.Error("master_filings is not in the job table")
	}
	if !slices.Equal(rec.dsns, []string{"fund-dsn"}) || len(rec.configs) != 1 {
		t.Fatalf("dsns %v, configs %v", rec.dsns, rec.configs)
	}
	c := rec.configs[0]
	if c.UserAgent != "agent mail" || c.DataURL != "https://data.sec.gov" || c.ArchiveURL != "https://www.sec.gov" || c.Clock == nil {
		t.Errorf("source config %+v", c)
	}
	// The job gets the embedded roster: 16 managers, two of them with two CIKs.
	links := 0
	for _, m := range rec.managers {
		links += len(m.Chain)
	}
	if len(rec.managers) != 16 || links != 18 || rec.managers[0].Chain[0] != (masterfilings.Link{CIK: "1067983", NameMatch: "BERKSHIRE"}) {
		t.Errorf("managers %+v", rec.managers)
	}
	if rec.closed != 1 {
		t.Errorf("store closed %d times, want once", rec.closed)
	}
}

// covers: A8
func TestMasterFilingsJobOffWithoutDSN(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv+"SEC_USER_AGENT=agent\n")
	rec := withMasterFilingsFakes(&r.a.deps)
	if err := runWired(r.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	got := jobIDs(r.jobs)
	if slices.Contains(got, "master_filings") || !slices.Contains(got, "fred_series") || !slices.Contains(got, "calendar_refresh") {
		t.Fatalf("jobs %v", got)
	}
	if len(rec.dsns) != 0 || len(rec.configs) != 0 {
		t.Errorf("store opened %v, source built %v", rec.dsns, rec.configs)
	}
	if log := r.log.String(); !strings.Contains(log, "master_filings") || !strings.Contains(log, "OT_PG_DSN_FUNDAMENTAL is not set") {
		t.Errorf("log %q names no reason", log)
	}

	// The scheduler also keeps the reason for the console.
	h := newOpenHarness(t, nil, true, nil)
	withMasterFilingsFakes(&h.a.deps)
	h.jc.notWired = newNotWiredRecorder(h.reasons, h.jc.f.clk)
	h.jc.f.d = h.a.deps
	h.jc.cfg.secAgent = "agent"
	if j, _, err := jobFamilies["master_filings"].build(t.Context(), h.a, h.jc); j != nil || err != nil {
		t.Fatalf("job %v err %v", j, err)
	}
	if err := h.jc.notWired.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(h.reasons.calls) != 1 || len(h.reasons.calls[0].rows) != 1 || h.reasons.calls[0].rows[0].Scope != "master_filings" ||
		h.reasons.calls[0].rows[0].Detail != "OT_PG_DSN_FUNDAMENTAL" {
		t.Fatalf("reasons %+v", h.reasons.calls)
	}
}
