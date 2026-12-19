package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/notify/notifytest"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// memCandidates is an in-memory candidate store: insert-only, and the newest run (latest ComputedAt) of a currency
// is the effective one, as internal/store/candidate reads it.
type memCandidates struct {
	rows []candidatecur.Row
}

func (m *memCandidates) InsertCandidates(ctx context.Context, rows []store.Candidate) (int, error) {
	out := make([]candidatecur.Row, len(rows))
	for i, r := range rows {
		out[i] = candidatecur.Row{Candidate: r, Currency: "USD"}
	}
	return m.InsertCandidatesIn(ctx, out)
}

func (m *memCandidates) InsertCandidatesIn(_ context.Context, rows []candidatecur.Row) (int, error) {
	m.rows = append(m.rows, rows...)
	return len(rows), nil
}

func (m *memCandidates) CandidatesIn(_ context.Context, day contracts.Day, kind, cur string) ([]candidatecur.Row, error) {
	var newest time.Time
	var run string
	for _, r := range m.rows {
		if r.Currency == cur && r.SessionDay == day && r.Kind == kind && (r.ComputedAt.After(newest) || run == "") {
			newest, run = r.ComputedAt, r.RunID
		}
	}
	out := []candidatecur.Row{}
	for _, r := range m.rows {
		if r.Currency == cur && r.SessionDay == day && r.Kind == kind && r.RunID == run {
			out = append(out, r)
		}
	}
	return out, nil
}

var guardDay = contracts.Day("2026-12-08")

// gate is the stored text of one blocked gate.
func gate(reason string) string {
	if reason == "" {
		return `[{"gate":"quote","status":"pass","reason":""}]`
	}
	return fmt.Sprintf(`[{"gate":"quote","status":"block","reason":%q}]`, reason)
}

// crow is one candidate row of underlying ul, contract inst; reason "" is an ok row.
func crow(ul, inst int, reason, run string, at time.Time) store.Candidate {
	st := "ok"
	if reason != "" {
		st = "blocked"
	}
	return store.Candidate{
		SessionDay: guardDay, RunID: run, Kind: "short_put", InstrumentID: inst, RuleVersion: "r1", Issuer: fmt.Sprintf("U%d", ul),
		UnderlyingID: ul, Status: st, Gates: gate(reason), BidEod: fmt.Sprintf("1.%02d", inst%100), ComputedAt: at,
	}
}

var guardMorning = time.Date(2026, 12, 8, 8, 6, 0, 0, time.UTC)

func guardAt(h int) time.Time { return guardMorning.Add(time.Duration(h) * time.Hour) }

type guardRig struct {
	mem    *memCandidates
	g      *candidateGuard
	sender *notifytest.Sender
	sent   *guardSent
}

func newGuardRig() *guardRig {
	m := &memCandidates{}
	s := &notifytest.Sender{}
	sent := &guardSent{}
	return &guardRig{mem: m, sender: s, sent: sent,
		g: newCandidateGuard(m, m, defaultGuardThresholds(), rejectAlerter{sender: s, sent: sent})}
}

type guardSent struct{ marks []store.SentMark }

func (m *guardSent) SentSince(_ context.Context, from contracts.Day) ([]store.SentMark, error) {
	var out []store.SentMark
	for _, k := range m.marks {
		if k.Day >= from {
			out = append(out, k)
		}
	}
	return out, nil
}
func (m *guardSent) MarkSent(_ context.Context, id string, day contracts.Day) error {
	m.marks = append(m.marks, store.SentMark{RuleID: id, Day: day})
	return nil
}
func (m *guardSent) Close() error { return nil }

func (r *guardRig) write(t *testing.T, rows ...store.Candidate) {
	t.Helper()
	if _, err := r.g.InsertCandidates(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
}

// effective is what the page reads: the rows of the newest run, by contract id to status.
func (r *guardRig) effective(t *testing.T) map[int]candidatecur.Row {
	t.Helper()
	rows, _ := r.mem.CandidatesIn(context.Background(), guardDay, "short_put", "USD")
	out := map[int]candidatecur.Row{}
	for _, row := range rows {
		out[row.InstrumentID] = row
	}
	return out
}

func okCount(m map[int]candidatecur.Row) int {
	n := 0
	for _, r := range m {
		if r.Status == "ok" {
			n++
		}
	}
	return n
}

// covers: A1
func TestWorseCandidatesKeepPreviousRows(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"stale_quote", "no_quote", "no_open_interest"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			r := newGuardRig()
			r.write(t, crow(1, 11, "", "run1", guardAt(0)), crow(1, 12, "", "run1", guardAt(0)), crow(1, 13, "", "run1", guardAt(0)))
			r.write(t, crow(1, 11, reason, "run2", guardAt(6)), crow(1, 12, reason, "run2", guardAt(6)), crow(1, 13, reason, "run2", guardAt(6)))
			eff := r.effective(t)
			if len(eff) != 3 || okCount(eff) != 3 {
				t.Fatalf("effective rows %d, ok %d; want 3 ok", len(eff), okCount(eff))
			}
			if got := eff[11]; got.RunID != "run2" || !got.ComputedAt.Equal(guardAt(6)) || got.Status != "ok" || got.BidEod != "1.11" {
				t.Fatalf("kept row %+v", got)
			}
		})
	}
}

// covers: A1
func TestWorseCandidatesKeepRowsOfAbsentContracts(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.write(t, crow(1, 11, "", "run1", guardAt(0)))
	r.write(t, crow(1, 12, "wide_spread", "run2", guardAt(6)))
	// the only ok contract is absent from the new run: an input fault by the rule
	if eff := r.effective(t); okCount(eff) != 1 || eff[11].Status != "ok" {
		t.Fatalf("effective %+v", eff)
	}
}

// covers: A2
func TestRealChangeReplacesCandidates(t *testing.T) {
	t.Parallel()
	ok3 := func(run string, at time.Time) []store.Candidate {
		return []store.Candidate{crow(1, 11, "", run, at), crow(1, 12, "", run, at), crow(1, 13, "", run, at)}
	}
	cases := []struct {
		name string
		now  func(at time.Time) []store.Candidate
	}{
		{"market judgement", func(at time.Time) []store.Candidate {
			return []store.Candidate{crow(1, 11, "wide_spread", "run2", at), crow(1, 12, "low_open_interest", "run2", at), crow(1, 13, "small_bid_size", "run2", at)}
		}},
		{"rule version", func(at time.Time) []store.Candidate {
			rows := []store.Candidate{crow(1, 11, "stale_quote", "run2", at), crow(1, 12, "stale_quote", "run2", at), crow(1, 13, "stale_quote", "run2", at)}
			for i := range rows {
				rows[i].RuleVersion = "r2"
			}
			return rows
		}},
		{"settings version", func(at time.Time) []store.Candidate {
			v := int64(7)
			rows := []store.Candidate{crow(1, 11, "stale_quote", "run2", at), crow(1, 12, "stale_quote", "run2", at), crow(1, 13, "stale_quote", "run2", at)}
			for i := range rows {
				rows[i].SettingsVersion = &v
			}
			return rows
		}},
		{"mostly market judgement", func(at time.Time) []store.Candidate {
			return []store.Candidate{crow(1, 11, "stale_quote", "run2", at), crow(1, 12, "yield", "run2", at), crow(1, 13, "funding", "run2", at)}
		}},
		{"ok count not clearly lower", func(at time.Time) []store.Candidate {
			return []store.Candidate{crow(1, 11, "", "run2", at), crow(1, 12, "", "run2", at), crow(1, 13, "stale_quote", "run2", at)}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newGuardRig()
			r.write(t, ok3("run1", guardAt(0))...)
			r.write(t, c.now(guardAt(6))...)
			eff := r.effective(t)
			want := 0
			for _, row := range c.now(guardAt(6)) {
				if row.Status == "ok" {
					want++
				}
			}
			if okCount(eff) != want {
				t.Fatalf("effective ok %d, want the new result's %d", okCount(eff), want)
			}
			if len(r.sender.Texts()) != 0 {
				t.Fatalf("alert sent: %v", r.sender.Texts())
			}
		})
	}
	t.Run("first run of the day", func(t *testing.T) {
		t.Parallel()
		r := newGuardRig()
		r.write(t, crow(1, 11, "stale_quote", "run1", guardAt(0)))
		if eff := r.effective(t); len(eff) != 1 || okCount(eff) != 0 {
			t.Fatalf("effective %+v", eff)
		}
	})
}

// covers: A3
func TestCarryOverIsPerUnderlying(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.write(t, crow(1, 11, "", "run1", guardAt(0)), crow(1, 12, "", "run1", guardAt(0)),
		crow(2, 21, "", "run1", guardAt(0)), crow(2, 22, "", "run1", guardAt(0)))
	r.write(t, crow(1, 11, "stale_quote", "run2", guardAt(6)), crow(1, 12, "stale_quote", "run2", guardAt(6)),
		crow(2, 21, "", "run2", guardAt(6)), crow(2, 22, "wide_spread", "run2", guardAt(6)), crow(2, 23, "", "run2", guardAt(6)))
	eff := r.effective(t)
	if len(eff) != 5 {
		t.Fatalf("effective rows %d, want 2 kept + 3 new", len(eff))
	}
	for _, id := range []int{11, 12} {
		if eff[id].Status != "ok" || eff[id].RunID != "run2" {
			t.Errorf("contract %d: %+v, want the kept ok row in run2", id, eff[id])
		}
	}
	if eff[22].Status != "blocked" || eff[23].Status != "ok" {
		t.Errorf("new rows of underlying 2 not taken: 22 %q 23 %q", eff[22].Status, eff[23].Status)
	}
}

// covers: A4
func TestCandidateRejectAlertOnce(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.write(t, crow(1, 11, "", "run1", guardAt(0)), crow(1, 12, "", "run1", guardAt(0)), crow(1, 13, "", "run1", guardAt(0)))
	r.write(t, crow(1, 11, "stale_quote", "run2", guardAt(6)), crow(1, 12, "stale_quote", "run2", guardAt(6)), crow(1, 13, "stale_quote", "run2", guardAt(6)))
	texts := r.sender.Texts()
	if len(texts) != 1 {
		t.Fatalf("alerts %v", texts)
	}
	for _, want := range []string{"U1", "3", "0", "stale_quote"} {
		if !strings.Contains(texts[0], want) {
			t.Errorf("alert %q lacks %q", texts[0], want)
		}
	}
	r.write(t, crow(1, 11, "stale_quote", "run3", guardAt(7)), crow(1, 12, "stale_quote", "run3", guardAt(7)), crow(1, 13, "stale_quote", "run3", guardAt(7)))
	if n := len(r.sender.Texts()); n != 1 {
		t.Fatalf("second rejection of the day sent again: %d alerts", n)
	}
}

// covers: A4
func TestCandidateRejectAlertMarkedOnlyOnSuccess(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.sender.SetErr(errors.New("down"))
	r.write(t, crow(1, 11, "", "run1", guardAt(0)))
	r.write(t, crow(1, 11, "stale_quote", "run2", guardAt(6)))
	if len(r.sent.marks) != 0 {
		t.Fatalf("marked after a failed send: %v", r.sent.marks)
	}
	if okCount(r.effective(t)) != 1 {
		t.Fatal("rows not kept when the alert fails")
	}
	r.sender.SetErr(nil)
	r.write(t, crow(1, 11, "stale_quote", "run3", guardAt(7)))
	if len(r.sender.Texts()) != 2 || len(r.sent.marks) != 1 {
		t.Fatalf("texts %d marks %v", len(r.sender.Texts()), r.sent.marks)
	}
}

// covers: A5
func TestCandidateGuardWired(t *testing.T) {
	t.Parallel()
	a, logs := testApp(t, candidateEnv)
	mem := &memCandidates{}
	var cl atomic.Int32
	var got optioncandidates.CandidateStores
	a.deps.openCandidateRW = func(context.Context, string) (candidateRW, error) {
		return &memCandidateRW{memCandidates: mem, closed: &cl}, nil
	}
	a.deps.newCandidateRule = func() compute.OptionCandidates { return fakeRule{} }
	a.deps.newOptionCandidates = func(st optioncandidates.CandidateStores, _ compute.OptionCandidates, _ []jobs.WatchEntry, _ clock.Clock) (contracts.Job, error) {
		got = st
		return candJobStub{id: jobOptionCandidates}, nil
	}
	f := jobFactory{d: a.deps}.withList(listRowsOf(jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: "AAA"}})...)
	if j, err := a.candidateJob(context.Background(), runOnceConfig{candidateDSN: "cand-dsn"}, &f, &closerSet{}); err != nil || j == nil {
		t.Fatalf("candidateJob: %v %v\n%s", j, err, logs)
	}
	ctx := context.Background()
	if _, err := got.Candidates.InsertCandidates(ctx, []store.Candidate{crow(1, 11, "", "run1", guardAt(0))}); err != nil {
		t.Fatal(err)
	}
	if _, err := got.Candidates.InsertCandidates(ctx, []store.Candidate{crow(1, 11, "stale_quote", "run2", guardAt(6))}); err != nil {
		t.Fatal(err)
	}
	// the JP job takes the writer from the factory
	jp, ok := f.candidates.(candidatecur.Writer)
	if !ok {
		t.Fatal("factory writer keeps no currency")
	}
	if _, err := jp.InsertCandidatesIn(ctx, []candidatecur.Row{{Candidate: crow(2, 21, "stale_quote", "run3", guardAt(6)), Currency: "JPY"}}); err != nil {
		t.Fatal(err)
	}
	usd, _ := mem.CandidatesIn(ctx, guardDay, "short_put", "USD")
	if len(usd) != 1 || usd[0].Status != "ok" {
		t.Fatalf("scheduled write was not compared: %+v", usd)
	}
}

// memCandidateRW is memCandidates as candidateRW.
type memCandidateRW struct {
	*memCandidates
	closed *atomic.Int32
}

func (m *memCandidateRW) Close() error { m.closed.Add(1); return nil }

// TestGuardAllowsSettingsChange: a same-day rerun under another settings version is a real change, not an input
// fault: the rows that stopped being ok are not carried over from the earlier run.
func TestGuardAllowsSettingsChange(t *testing.T) {
	t.Parallel()
	withVersion := func(v int64, rows ...store.Candidate) []store.Candidate {
		for i := range rows {
			rows[i].SettingsVersion = &v
		}
		return rows
	}
	r := newGuardRig()
	r.write(t, withVersion(5, crow(1, 11, "", "run1", guardAt(0)), crow(1, 12, "", "run1", guardAt(0)), crow(1, 13, "", "run1", guardAt(0)))...)
	r.write(t, withVersion(6, crow(1, 11, "stale_quote", "run2", guardAt(6)), crow(1, 12, "stale_quote", "run2", guardAt(6)),
		crow(1, 13, "stale_quote", "run2", guardAt(6)))...)
	if eff := r.effective(t); okCount(eff) != 0 {
		t.Fatalf("effective ok %d, want the rerun of the other settings version as it is", okCount(eff))
	}
	if len(r.sender.Texts()) != 0 {
		t.Fatalf("alert sent: %v", r.sender.Texts())
	}
}

// covers: A1
func TestCandidateGuardNewUnderlying(t *testing.T) {
	t.Parallel()
	for _, cur := range []string{"USD", "JPY"} {
		t.Run(cur, func(t *testing.T) {
			t.Parallel()
			r := newGuardRig()
			ctx := context.Background()
			put := func(rows ...store.Candidate) {
				in := make([]candidatecur.Row, len(rows))
				for i, c := range rows {
					in[i] = candidatecur.Row{Candidate: c, Currency: cur}
				}
				if _, err := r.g.InsertCandidatesIn(ctx, in); err != nil {
					t.Fatal(err)
				}
			}
			put(crow(1, 11, "", "run1", guardAt(0)))
			put(crow(1, 11, "", "run2", guardAt(6)), crow(2, 21, "", "run2", guardAt(6)), crow(2, 22, "", "run2", guardAt(6)))
			rows, _ := r.mem.CandidatesIn(ctx, guardDay, "short_put", cur)
			if len(rows) != 3 {
				t.Fatalf("effective rows %d, want 3 (old underlying plus 2 new rows)", len(rows))
			}
		})
	}
}

// covers: A2
func TestCandidateGuardNewAndWorseTogether(t *testing.T) {
	t.Parallel()
	r := newGuardRig()
	r.write(t, crow(1, 11, "", "run1", guardAt(0)), crow(1, 12, "", "run1", guardAt(0)))
	r.write(t, crow(1, 11, "stale_quote", "run2", guardAt(6)), crow(1, 12, "stale_quote", "run2", guardAt(6)),
		crow(2, 21, "", "run2", guardAt(6)))
	eff := r.effective(t)
	if len(eff) != 3 || okCount(eff) != 3 {
		t.Fatalf("effective rows %d, ok %d; want 3 ok", len(eff), okCount(eff))
	}
	if eff[11].Status != "ok" || eff[21].RunID != "run2" {
		t.Fatalf("old kept %+v, new %+v", eff[11], eff[21])
	}
}
