package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

const (
	faultDay   = contracts.Day("2026-12-08")
	jobFaultZh = "任务故障" // 任务故障 (the guarded trees hold no Chinese literal)
	badSymbol  = `symbol "USD.JPY" of a JPY instrument has a dot`
)

// faultJob is a job that plans a fixed set of keys.
type faultJob struct {
	contracts.Job
	id   string
	keys []contracts.ExpectedKey
}

func (j faultJob) ID() string { return j.id }
func (j faultJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return j.keys, "h", nil
}

func fkey(ds, subject string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: ds, SubjectKey: subject}
}

func failedRun(id string, k contracts.ExpectedKey, code, line string) store.Run {
	return store.Run{ID: id, Day: faultDay, Key: k, Status: store.RunDone, ErrorCode: code, ErrorLine: line}
}

// later marks a run as finished after the runs the helper builds by default (which have no finish time).
func later(r store.Run) store.Run {
	r.FinishedAt = time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	return r
}

type faultRig struct {
	ops    *cgOps
	sender *notifytest.Sender
	sent   *memSent
	logs   *bytes.Buffer
	alert  *faultAlerter
}

func newFaultRig(keys ...contracts.ExpectedKey) *faultRig {
	r := &faultRig{ops: newCGOps(), sender: &notifytest.Sender{}, sent: &memSent{}, logs: &bytes.Buffer{}}
	log := slog.New(slog.NewTextHandler(r.logs, nil))
	r.alert = newFaultAlerter([]contracts.Job{faultJob{id: "fx_refresh", keys: keys}}, r.sent, r.sender, log)
	return r
}

func (r *faultRig) pass(t *testing.T) {
	t.Helper()
	r.alert.Pass(t.Context(), r.ops, faultDay)
}

func TestFaultAlertOnceWithErrorLine(t *testing.T) {
	// covers: A1
	t.Parallel()
	a, b, c := fkey("obs.fx_rate", "USD.JPY"), fkey("obs.fx_rate", "EUR.USD"), fkey("obs.fx_rate", "GBP.USD")
	r := newFaultRig(a, b, c, fkey("obs.fx_rate", "JPY.USD"), fkey("obs.fx_rate", "CHF.USD"))
	r.ops.runs[faultDay] = []store.Run{
		failedRun("r1", a, "fault", badSymbol),
		failedRun("r2", b, "fault", badSymbol),
		failedRun("r3", c, "permanent", "not listed"), // a whitelisted data fact: no alert of its own
		failedRun("r4", fkey("obs.fx_rate", "JPY.USD"), "permanent", "not listed"),
	}
	r.pass(t)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sent %d texts %q, want 1", len(texts), texts)
	}
	for _, want := range []string{"fx_refresh", "obs.fx_rate", string(faultDay), "2", badSymbol} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("text %q lacks %q", texts[0], want)
		}
	}
	if strings.Contains(texts[0], jobFaultZh) {
		t.Errorf("a partial failure is no job fault: %q", texts[0])
	}
	r.pass(t)                                                                                          // a later tick, same line: nothing
	r.ops.runs[faultDay] = append(r.ops.runs[faultDay], later(failedRun("r6", a, "fault", badSymbol))) // a retry, same line
	r.pass(t)
	if got := len(r.sender.Texts()); got != 1 {
		t.Fatalf("same job, day and line sent %d texts, want 1", got)
	}
	r.ops.runs[faultDay] = append(r.ops.runs[faultDay], later(failedRun("r7", b, "fault", "another failure")))
	r.pass(t)
	if got := len(r.sender.Texts()); got != 2 {
		t.Fatalf("a new line sent %d texts in all, want 2", got)
	}
}

func TestAllKeysFailedAlertsJobFault(t *testing.T) {
	// covers: A2
	t.Parallel()
	a, b := fkey("obs.fx_rate", "USD.JPY"), fkey("obs.fx_rate", "EUR.USD")
	r := newFaultRig(a, b)
	// partial: one key failed, one has no run yet (not due); then one still running
	r.ops.runs[faultDay] = []store.Run{failedRun("r1", a, "permanent", "not listed")}
	r.pass(t)
	r.ops.runs[faultDay] = append(r.ops.runs[faultDay], store.Run{ID: "r2", Day: faultDay, Key: b, Status: store.RunRunning})
	r.pass(t)
	if got := r.sender.Texts(); len(got) != 0 {
		t.Fatalf("partial or running sent %q, want none", got)
	}
	r.ops.runs[faultDay][1] = failedRun("r2", b, "retryable", "timeout talking to the gateway")
	r.pass(t)
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("sent %d texts %q, want 1 job fault", len(texts), texts)
	}
	for _, want := range []string{jobFaultZh, "fx_refresh", string(faultDay), "2", "not listed"} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("text %q lacks %q", texts[0], want)
		}
	}
	r.pass(t)
	if got := len(r.sender.Texts()); got != 1 {
		t.Fatalf("a job fault was sent %d times, want once", got)
	}
}

func TestFaultAlertSendFailureRetried(t *testing.T) {
	// covers: A4
	t.Parallel()
	a := fkey("obs.fx_rate", "USD.JPY")
	r := newFaultRig(a)
	r.ops.runs[faultDay] = []store.Run{failedRun("r1", a, "fault", badSymbol)}
	r.sender.SetErr(errors.New("telegram said boom-reason"))
	r.pass(t)
	if len(r.sent.marks) != 0 {
		t.Fatalf("marks %v after a failed send, want none", r.sent.marks)
	}
	if !strings.Contains(r.logs.String(), "boom-reason") {
		t.Fatalf("the log lacks the failure reason: %s", r.logs.String())
	}
	r.sender.SetErr(nil)
	r.pass(t)
	if len(r.sent.marks) == 0 {
		t.Fatal("no mark after the retry succeeded")
	}
	n := len(r.sender.Texts())
	r.pass(t)
	if got := len(r.sender.Texts()); got != n {
		t.Fatalf("sent again after success: %d texts, want %d", got, n)
	}
}

type stubSync struct{ calls int }

func (s *stubSync) Sync(context.Context, contracts.Day, map[string]string) error {
	s.calls++
	return nil
}
func (s *stubSync) SyncKeys(context.Context, contracts.Day) error { s.calls++; return nil }

func TestFaultAlertWiredForSchedulerAndConsole(t *testing.T) {
	// covers: A5
	t.Parallel()
	a := fkey("obs.fx_rate", "USD.JPY")
	for _, tc := range []struct {
		name string
		run  func(*gapSyncers, store.OpsLedger) error
	}{
		{"scheduler", func(g *gapSyncers, ops store.OpsLedger) error {
			return g.Full(ops, nil, clockwork.NewFakeClock()).Sync(t.Context(), faultDay, nil)
		}},
		{"console", func(g *gapSyncers, ops store.OpsLedger) error {
			return g.Keys(ops, nil, clockwork.NewFakeClock()).SyncKeys(t.Context(), faultDay)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newFaultRig(a)
			r.ops.runs[faultDay] = []store.Run{failedRun("r1", a, "fault", badSymbol)}
			inner := &stubSync{}
			g := newGapSyncers(
				func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.GapSyncer { return inner },
				func(store.OpsLedger, store.SchedulerLedger, clockwork.Clock) runner.KeyGapSyncer { return inner },
			)
			g.SetFaultAlerter(r.alert) // set after the syncer is built, as the production assembly does
			if err := tc.run(g, r.ops); err != nil {
				t.Fatal(err)
			}
			if inner.calls != 1 {
				t.Fatalf("the inner syncer ran %d times, want 1", inner.calls)
			}
			if got := r.sender.Texts(); len(got) != 1 || !strings.Contains(got[0], badSymbol) {
				t.Fatalf("sent %q, want one alert with the error line", got)
			}
		})
	}
}

// ivJPRig is a rig for iv_history_jp, whose two keys have both failed on faultDay.
func ivJPRig() *faultRig {
	a, b := fkey("readings.iv", "7203"), fkey("readings.iv", "6758")
	r := newFaultRig(a, b)
	job := faultJob{id: "iv_history_jp", keys: []contracts.ExpectedKey{a, b}}
	log := slog.New(slog.NewTextHandler(r.logs, nil))
	r.alert = newFaultAlerter([]contracts.Job{job}, r.sent, r.sender, log)
	r.ops.runs[faultDay] = []store.Run{
		failedRun("r1", a, "retryable", "historical data request timed out"),
		failedRun("r2", b, "retryable", "historical data request timed out"),
	}
	return r
}

func TestFaultAlertSkipsHistoryJobWhileFarmBroken(t *testing.T) {
	// covers: A1
	t.Parallel()
	r := ivJPRig()
	r.alert.farm = &farmGate{}
	r.alert.farm.set(true)
	r.pass(t)
	if got := r.sender.Texts(); len(got) != 0 {
		t.Fatalf("farm_broken: sent %q, want none", got)
	}
}

func TestFaultAlertSendsHistoryJobAfterRecovery(t *testing.T) {
	// covers: A2
	// No-Red: the job fault alert for an all-failed day already exists; this protects it once the farm is back.
	t.Parallel()
	r := ivJPRig()
	r.alert.farm = &farmGate{}
	r.alert.farm.set(true)
	r.pass(t)
	r.alert.farm.set(false)
	r.pass(t)
	texts := r.sender.Texts()
	if len(texts) != 1 || !strings.Contains(texts[0], jobFaultZh) || !strings.Contains(texts[0], "iv_history_jp") {
		t.Fatalf("after recovery sent %q, want one job fault of iv_history_jp", texts)
	}
}
