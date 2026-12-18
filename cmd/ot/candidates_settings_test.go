package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/store/ownerset"
)

// settingsOwner is an owner settings store with one stored value and a fixed version; it counts the Version reads.
type settingsOwner struct {
	fakeOwnerStore
	version  int64
	versions atomic.Int32
}

func (o *settingsOwner) Params(context.Context, time.Time) ([]ownerset.Param, error) {
	return []ownerset.Param{{Key: "short_put.jp.max_dte", Value: "50"}}, nil
}

func (o *settingsOwner) Version(context.Context, time.Time) (int64, error) {
	o.versions.Add(1)
	return o.version, nil
}

// covers: A3
func TestCandidatesWiredWithSettings(t *testing.T) {
	t.Parallel()
	a, logs := testApp(t, "OT_PG_DSN_PAGES=pages-dsn\n")
	owner := &settingsOwner{version: 9}
	a.deps.openOwnerSet = func(context.Context, string) (ownerset.Store, error) { return owner, nil }
	clk := clockwork.NewFakeClockAt(utcAt("2026-12-03T05:12:00Z"))
	cs := newChainStore(prevDay, "2026-11-28", "2026-12-01", prevDay, recDay)
	f := candidatesFactory(cs, clk, false)
	a.candidateDelta(t.Context(), &f, &closerSet{})

	us, err := f.optionCandidates()
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := us.Plan(t.Context(), recDay)
	if err != nil {
		t.Fatal(err)
	}
	if res := us.Run(t.Context(), recDay, keys); res.Err != nil || res.Returned == 0 {
		t.Fatalf("US run: %+v\n%s", res, logs)
	}
	rows := cs.writes()
	if len(rows) != 1 || rows[0][0].SettingsVersion == nil || *rows[0][0].SettingsVersion != 9 {
		t.Fatalf("US rows %+v, want settings_version 9", rows)
	}

	f.d.newCurrencyRule = newDeps().newCurrencyRule
	jp, _, err := buildCandidatesJP(a, &jobCtx{f: &f, extra: &closerSet{}})
	if err != nil || jp == nil {
		t.Fatalf("build JP: %v %v\n%s", jp, err, logs)
	}
	jp.Run(t.Context(), recDay, nil)
	if n := owner.versions.Load(); n != 2 {
		t.Fatalf("settings version read %d times after one US and one JP run, want 2", n)
	}
}
