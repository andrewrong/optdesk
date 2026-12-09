package main

import (
	"context"
	"errors"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
)

func TestNewDepsFilled(t *testing.T) {
	t.Parallel()
	v := reflect.ValueOf(newDeps())
	for i := range v.NumField() {
		// openIndexIDs is nil by design until the index-ids-bind issue sets its default.
		// pageList is empty by design: every page is built through the table of pages and the registered families.
		if n := v.Type().Field(i).Name; n == "openIndexIDs" || n == "pageList" {
			continue
		}
		if v.Field(i).IsNil() {
			t.Errorf("field %s is nil", v.Type().Field(i).Name)
		}
	}
}

func jobIDs(js []contracts.Job) []string {
	var ids []string
	for _, j := range js {
		ids = append(ids, j.ID())
	}
	return ids
}

func TestRunOnceWiresSixJobs(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv)
	if err := runWired(r.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"fred_series", "option_eod", "quote_snapshot", "compute_figures", "compute_figures_jp", "option_eod_index",
		"calendar_refresh", "earnings_refresh", "earnings_refresh_jp"}
	if got := jobIDs(r.jobs); !slices.Equal(got, want) {
		t.Fatalf("jobs %v, want %v", got, want)
	}
}

func TestRunOnceNeedsLoaderDSN(t *testing.T) {
	t.Parallel()
	const sentinel = "sentinel-loader-dsn"
	for name, env := range map[string]string{
		"absent": strings.Replace(fullEnv, "OT_PG_DSN_LOADER=loader-dsn\n", "", 1),
		"empty":  strings.Replace(fullEnv, "OT_PG_DSN_LOADER=loader-dsn\n", "OT_PG_DSN_LOADER=\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, env)
			err := runWired(r.a, nil)
			if err == nil || !strings.Contains(err.Error(), store.DSNEnvLoader) || len(r.ev.list()) != 0 {
				t.Fatalf("err %v events %v", err, r.ev.list())
			}
		})
	}
	// The value of the line never reaches the error when its open fails.
	r := newRig(t, strings.Replace(fullEnv, "loader-dsn", sentinel, 1))
	r.fail["sd-loader"] = errorString("dial " + sentinel)
	err := runWired(r.a, nil)
	if err == nil || !strings.Contains(err.Error(), store.DSNEnvLoader) || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("err %v", err)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestDemoProfileOpensNoStore(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*app) error{
		"run-once": func(a *app) error { return runWired(a, nil) },
		"backfill": func(a *app) error { return backfillWired(a, []string{"--day", "2026-03-04"}) },
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := testApp(t, fullEnv)
			a.profile.Name = "demo"
			var opened, closed atomic.Int32
			var got contracts.Day
			runOnceFakes(a, &opened, &closed, &got)
			if err := run(a); err == nil || opened.Load() != 0 {
				t.Fatalf("err %v opened %d", err, opened.Load())
			}
		})
	}
	t.Run("serve", demoServeOpensNoStore)
}

func TestEarningsRefreshRegistered(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv)
	body := "[[underlying]]\nissuer = \"cik:0000320193\"\nmarket = \"US\"\nsymbol = \"AAPL\"\nbuy_price = \"150\"\n"
	r.list.rows = listRowsFromWatch(t, body)
	if err := runWired(r.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	got := jobIDs(r.jobs)
	if len(got) == 0 || got[len(got)-1] != "earnings_refresh_jp" {
		t.Fatalf("jobs %v", got)
	}
	if r.dsn["events"] != "events-dsn" {
		t.Fatalf("events store opened with %q", r.dsn["events"])
	}
	if len(r.earnWatch) != 1 || r.earnWatch[0].Issuer != "cik:0000320193" || r.earnWatch[0].BuyPrice != "150" {
		t.Fatalf("watch list %+v", r.earnWatch)
	}
	if r.avCfg.APIKey != alphaTestKey || r.avCfg.BaseURL != alphaVantageBaseURL {
		t.Fatalf("source config %+v", r.avCfg)
	}
	if len(r.earnSrcs) != 1 {
		t.Fatalf("sources %v", r.earnSrcs)
	}
	if _, ok := r.earnSrcs["JP"]; ok {
		t.Fatal("JP has no source yet: its entries get unsupported rows")
	}

	// backfill takes the same six jobs.
	if err := backfillWired(r.a, []string{"--day", "2026-11-04"}); err != nil || len(r.jobs) != 9 {
		t.Fatalf("backfill err %v jobs %d", err, len(r.jobs))
	}
}

func TestRunOnceRefusesBadWatchList(t *testing.T) {
	t.Parallel()
	r := newRig(t, fullEnv)
	body := "[[underlying]]\nissuer = \"cik:0000320193\"\nmarket = \"XX\"\n"
	if err := writeFile(r.a.getenv("OT_HOME")+"/watch.toml", body); err != nil {
		t.Fatal(err)
	}
	err := runWired(r.a, nil)
	if err == nil || !strings.Contains(err.Error(), "cik:0000320193") || strings.Contains(err.Error(), r.a.getenv("OT_HOME")) || len(r.ev.list()) != 0 {
		t.Fatalf("err %v events %v", err, r.ev.list())
	}
}

func TestSetupLineEqualsOwnersetConst(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../internal/store/setup/setup.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`dsnEnvSettings\s*=\s*"([^"]+)"`).FindSubmatch(src)
	if m == nil || string(m[1]) != ownerset.DSNEnvSettings {
		t.Fatalf("setup literal %q, ownerset %q", m, ownerset.DSNEnvSettings)
	}
}

// hoursMarker is the master line for which the test opener of the notice store succeeds; any other value fails.
const hoursMarker = "hours-ok-dsn"

// fakeHoursStore is the notice store the test opener hands out.
type fakeHoursStore struct{}

func (fakeHoursStore) Notices(context.Context) ([]hoursnotice.Notice, error) { return nil, nil }
func (fakeHoursStore) Replace(context.Context, string, []hoursnotice.Notice) error {
	return nil
}
func (fakeHoursStore) Close() error { return nil }

// init is the one write of openHoursNotices, before any test runs: the marker line opens a fake store and every
// other line fails, so the job lists of the other rigs stay as they are.
func init() {
	openHoursNotices = func(_ context.Context, dsn string) (hoursnotice.Store, error) {
		if dsn != hoursMarker {
			return nil, errors.New("no notice store in this test")
		}
		return fakeHoursStore{}, nil
	}
}

func TestHoursFamilyOpenFails(t *testing.T) {
	t.Parallel()
	hoursIDs := []string{"calendar_hours_us", "calendar_hours_jp"}
	r := newRig(t, fullEnv)
	if err := runWired(r.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	got := jobIDs(r.jobs)
	log := r.log.String()
	for _, id := range hoursIDs {
		if slices.Contains(got, id) {
			t.Errorf("job %s built though the open failed: %v", id, got)
		}
		if n := strings.Count(log, "job="+id); n != 1 {
			t.Errorf("%d Warn lines name %s, want 1: %s", n, id, log)
		}
	}
	if strings.Contains(log, "master-dsn") || !strings.Contains(log, "OT_PG_DSN_MASTER") {
		t.Errorf("the line is named, the DSN is not: %s", log)
	}

	ok := newRig(t, strings.Replace(fullEnv, "master-dsn", hoursMarker, 1))
	if err := runWired(ok.a, []string{"--day", "2026-11-04"}); err != nil {
		t.Fatal(err)
	}
	got = jobIDs(ok.jobs)
	for _, id := range hoursIDs {
		if !slices.Contains(got, id) {
			t.Errorf("job %s missing with the marker line: %v", id, got)
		}
	}
}
