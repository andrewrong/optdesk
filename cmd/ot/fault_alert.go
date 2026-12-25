package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/template"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
)

// The Chinese texts are template files: the Go trees of cmd/ot hold no Chinese (english_test.go).
var (
	//go:embed fault_error_zh.tmpl
	faultErrorSource string
	//go:embed fault_job_zh.tmpl
	faultJobSource string
	//go:embed fault_hint_zh.tmpl
	faultHintSource string

	faultErrorText = template.Must(template.Must(template.New("fault_error").Parse(faultErrorSource)).Parse(faultHintSource))
	faultJobText   = template.Must(template.Must(template.New("fault_job").Parse(faultJobSource)).Parse(faultHintSource))
)

// faultAlerter sends the immediate alerts of a failed run, through the notify sender and the sent store the other
// notifiers use. Two kinds, each once per job and day: the first non-whitelisted error line (fault code), and a job
// fault when every planned key of the job has failed. A mark is written only after the send succeeded, so a failed
// send is tried again on the next pass.
type faultAlerter struct {
	jobs   []contracts.Job
	sent   store.SentStore
	sender notify.Sender
	log    *slog.Logger
	// farm tells whether a gateway reports farm_broken; nil means never.
	farm *farmGate
}

// farmGate holds whether a gateway reports farm_broken now. The gateway pass sets it, the fault alerter reads it.
type farmGate struct {
	mu     sync.Mutex
	broken bool
}

func (g *farmGate) set(b bool) {
	g.mu.Lock()
	g.broken = b
	g.mu.Unlock()
}

func (g *farmGate) isBroken() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.broken
}

func newFaultAlerter(jobs []contracts.Job, sent store.SentStore, s notify.Sender, log *slog.Logger) *faultAlerter {
	return &faultAlerter{jobs: jobs, sent: sent, sender: s, log: log}
}

type faultFacts struct {
	Job, Datasets, Line string
	Day                 contracts.Day
	Failed, Planned     int
	// Hint names the explanation of fault_hint_zh.tmpl that follows the text; empty means none.
	Hint string
}

// hintOf is the hint of an error line: what the owner has to do about a flex token that IBKR refuses.
func hintOf(line string) string {
	switch {
	case strings.Contains(line, "flex_error code=1012"):
		return "flex_token_expired"
	case strings.Contains(line, "flex_error code=1015"):
		return "flex_token_invalid"
	}
	return ""
}

// Pass reads the plan and the runs of day and sends what is new. It never fails the caller: a problem is logged.
func (f *faultAlerter) Pass(ctx context.Context, ops store.OpsLedger, day contracts.Day) {
	defer func() {
		if recover() != nil {
			f.log.Error("fault alert panicked", "component", "ot", "class", "panic")
		}
	}()
	runs, err := ops.Runs(ctx, day)
	if err != nil {
		f.warn("read runs for the fault alert failed", "", err)
		return
	}
	marks, err := f.sent.SentSince(ctx, day)
	if err != nil {
		f.warn("read sent marks for the fault alert failed", "", err)
		return
	}
	said := map[string]bool{}
	for _, m := range marks {
		if m.Day == day {
			said[m.RuleID] = true
		}
	}
	last := latestKeyRuns(runs)
	for _, j := range f.jobs {
		keys, _, err := j.Plan(ctx, day)
		if err != nil {
			f.warn("plan the job for the fault alert failed", j.ID(), err)
			continue
		}
		f.passJob(ctx, j.ID(), day, keys, last, said)
	}
}

// latestKeyRuns is the run that counts for each key: one still running wins, else the one finished last.
func latestKeyRuns(runs []store.Run) map[contracts.ExpectedKey]store.Run {
	out := map[contracts.ExpectedKey]store.Run{}
	for _, r := range runs {
		cur, ok := out[r.Key]
		switch {
		case !ok, cur.Status != store.RunRunning && (r.Status == store.RunRunning || r.FinishedAt.After(cur.FinishedAt)):
			out[r.Key] = r
		}
	}
	return out
}

func (f *faultAlerter) passJob(
	ctx context.Context, job string, day contracts.Day, keys []contracts.ExpectedKey, last map[contracts.ExpectedKey]store.Run, said map[string]bool,
) {
	var failed []store.Run
	for _, k := range keys {
		if r, ok := last[k]; ok && r.Status == store.RunDone && r.ErrorCode != "" {
			failed = append(failed, r)
		}
	}
	if len(failed) == 0 {
		return
	}
	// A hung history farm explains the failures of a history job: the gateway notice tells the owner to restart it.
	// The job fault is not marked, so a day still all failed after the farm is back is reported then.
	hung := f.farm.isBroken() && slices.Contains(historyJobs, baseIDOf(job))
	if len(failed) == len(keys) && !hung && !said[jobFaultRule(job)] {
		facts := faultFacts{
			Job: job, Datasets: datasetsOf(failed), Day: day, Failed: len(failed), Planned: len(keys),
			Line: failed[0].ErrorLine, Hint: hintOf(failed[0].ErrorLine),
		}
		if f.send(ctx, faultJobText, facts, day, jobFaultRule(job)) {
			said[jobFaultRule(job)] = true
			if failed[0].ErrorCode == reconcile.FaultCode {
				f.mark(ctx, lineRule(job, failed[0].ErrorLine), day, said)
			}
		}
	}
	for _, line := range faultLines(failed) {
		rule := lineRule(job, line)
		if said[rule] {
			continue
		}
		var n []store.Run
		for _, r := range failed {
			if r.ErrorCode == reconcile.FaultCode && r.ErrorLine == line {
				n = append(n, r)
			}
		}
		facts := faultFacts{Job: job, Datasets: datasetsOf(n), Day: day, Failed: len(n), Planned: len(keys), Line: line, Hint: hintOf(line)}
		if f.send(ctx, faultErrorText, facts, day, rule) {
			said[rule] = true
		}
	}
}

// faultLines are the distinct error lines of the non-whitelisted failures, in order of first appearance.
func faultLines(failed []store.Run) []string {
	var out []string
	for _, r := range failed {
		if r.ErrorCode == reconcile.FaultCode && !slices.Contains(out, r.ErrorLine) {
			out = append(out, r.ErrorLine)
		}
	}
	return out
}

func datasetsOf(rs []store.Run) string {
	set := map[string]bool{}
	for _, r := range rs {
		set[r.Key.DatasetID] = true
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

func jobFaultRule(job string) string { return "job_fault:" + job }

func lineRule(job, line string) string {
	h := sha256.Sum256([]byte(line))
	return "fault_line:" + job + ":" + hex.EncodeToString(h[:6])
}

// send formats and sends one text and marks it only after the send; it reports whether the alert is now sent.
func (f *faultAlerter) send(ctx context.Context, t *template.Template, facts faultFacts, day contracts.Day, rule string) bool {
	var b strings.Builder
	if err := t.Execute(&b, facts); err != nil {
		f.warn("format the fault alert failed", facts.Job, err)
		return false
	}
	if err := f.sender.Send(ctx, strings.TrimSpace(b.String())); err != nil {
		f.warn("send the fault alert failed", facts.Job, err)
		return false
	}
	if err := f.sent.MarkSent(ctx, rule, day); err != nil {
		f.warn("mark the fault alert sent failed", facts.Job, err)
		return false
	}
	return true
}

func (f *faultAlerter) mark(ctx context.Context, rule string, day contracts.Day, said map[string]bool) {
	if err := f.sent.MarkSent(ctx, rule, day); err != nil {
		f.warn("mark the fault alert sent failed", "", err)
		return
	}
	said[rule] = true
}

func (f *faultAlerter) warn(msg, job string, err error) {
	f.log.Warn(msg, "component", "ot", "job", job, "class", errorClass(err), "err", causeText(err))
}

// faultSlot holds the alerter the kit hands to its syncers; it is filled after the syncers are built.
type faultSlot struct {
	mu sync.RWMutex
	f  *faultAlerter
}

func (s *faultSlot) set(f *faultAlerter) { s.mu.Lock(); s.f = f; s.mu.Unlock() }

func (s *faultSlot) pass(ctx context.Context, ops store.OpsLedger, day contracts.Day) {
	s.mu.RLock()
	f := s.f
	s.mu.RUnlock()
	if f != nil {
		f.Pass(ctx, ops, day)
	}
}

// faultSyncer runs the alert pass after the inner syncer, whatever the inner result; the inner error is returned.
type faultSyncer struct {
	full  runner.GapSyncer
	keys  runner.KeyGapSyncer
	ops   store.OpsLedger
	alert *faultSlot
}

func (s faultSyncer) Sync(ctx context.Context, day contracts.Day, disabled map[string]string) error {
	err := s.full.Sync(ctx, day, disabled)
	s.alert.pass(ctx, s.ops, day)
	return err
}

// ClearJobGaps implements sched.JobGapClearer for the scheduler's syncer; a syncer without it clears nothing.
func (s faultSyncer) ClearJobGaps(ctx context.Context, disabled map[string]string) error {
	if c, ok := s.full.(sched.JobGapClearer); ok {
		return c.ClearJobGaps(ctx, disabled)
	}
	return nil
}

func (s faultSyncer) SyncKeys(ctx context.Context, day contracts.Day) error {
	err := s.keys.SyncKeys(ctx, day)
	s.alert.pass(ctx, s.ops, day)
	return err
}
