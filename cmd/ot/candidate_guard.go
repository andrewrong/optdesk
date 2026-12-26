package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// guardThresholds decide when a new candidate result is clearly worse than the effective one of the day.
type guardThresholds struct {
	// MaxOkShare: the new ok count must be below this share of the effective ok count.
	MaxOkShare float64
	// MinFaultShare: at least this share of the lost contracts is absent or blocked by an input fault.
	MinFaultShare float64
	// InputFaults are the block reasons that mean the input is missing or stale.
	InputFaults []string
}

func defaultGuardThresholds() guardThresholds {
	return guardThresholds{
		MaxOkShare: 0.5, MinFaultShare: 0.5,
		InputFaults: []string{"no_quote", "no_bid", "no_ask", "bad_quote", "stale_quote", "frozen_quote", "no_spot", "no_open_interest"},
	}
}

// candidateRejection is one underlying whose previous rows were kept.
type candidateRejection struct {
	Currency, Symbol string
	UnderlyingID     int
	Day              string
	OkBefore, OkNow  int
	Reason           string
}

// rejectNotifier tells the owner of the rejections of one write; it never fails the write.
type rejectNotifier interface {
	RejectAll(ctx context.Context, rej []candidateRejection)
}

// candidateGuard writes candidate rows through inner, keeping the previous rows of an underlying whose new result is
// clearly worse because of its input.
type candidateGuard struct {
	inner store.CandidateWriter
	read  candidatecur.Reader
	th    guardThresholds
	alert rejectNotifier

	mu   sync.Mutex
	kept map[string]map[int]bool // run id -> underlyings of USD short_put whose previous rows were kept
}

func newCandidateGuard(inner store.CandidateWriter, read candidatecur.Reader, th guardThresholds, alert rejectNotifier) *candidateGuard {
	return &candidateGuard{inner: inner, read: read, th: th, alert: alert, kept: map[string]map[int]bool{}}
}

// markKept records the underlyings of a run whose previous rows were kept; strategy_result follows this conclusion.
func (g *candidateGuard) markKept(runID string, rej []candidateRejection) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.kept[runID] == nil {
		g.kept[runID] = map[int]bool{}
	}
	for _, r := range rej {
		g.kept[runID][r.UnderlyingID] = true
	}
}

// keptUnderlyings is the set of underlyings of the run whose previous candidate rows were kept.
func (g *candidateGuard) keptUnderlyings(runID string) map[int]bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return maps.Clone(g.kept[runID])
}

// CandidatesIn reads the rows of the newest run of a day, which a run for some stocks writes again for the others.
func (g *candidateGuard) CandidatesIn(ctx context.Context, day contracts.Day, kind, currency string) ([]candidatecur.Row, error) {
	return g.read.CandidatesIn(ctx, day, kind, currency)
}

func (g *candidateGuard) InsertCandidates(ctx context.Context, rows []store.Candidate) (int, error) {
	in := make([]candidatecur.Row, len(rows))
	for i, r := range rows {
		in[i] = candidatecur.Row{Candidate: r, Currency: "USD"}
	}
	out, rej := g.decide(ctx, in)
	plain := make([]store.Candidate, len(out))
	for i, r := range out {
		plain[i] = r.Candidate
	}
	n, err := g.inner.InsertCandidates(ctx, plain)
	if err != nil {
		return n, err
	}
	g.tell(ctx, rej)
	return n, nil
}

func (g *candidateGuard) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	w, ok := g.inner.(candidatecur.Writer)
	if !ok {
		return 0, errors.New("candidate guard: the store keeps no currency")
	}
	out, rej := g.decide(ctx, rows)
	n, err := w.InsertCandidatesIn(ctx, out)
	if err != nil {
		return n, err
	}
	g.tell(ctx, rej)
	return n, nil
}

func (g *candidateGuard) tell(ctx context.Context, rej []candidateRejection) {
	if g.alert == nil || len(rej) == 0 {
		return
	}
	g.alert.RejectAll(ctx, rej)
}

type runKey struct {
	day  contracts.Day
	kind string
	cur  string
}

// decide returns the rows to write: the new rows, with the previous rows of each clearly worse underlying instead of
// its new ones. A read failure keeps the new rows as they are.
func (g *candidateGuard) decide(ctx context.Context, rows []candidatecur.Row) ([]candidatecur.Row, []candidateRejection) {
	groups := map[runKey][]candidatecur.Row{}
	var order []runKey
	for _, r := range rows {
		k := runKey{r.SessionDay, r.Kind, r.Currency}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	var out []candidatecur.Row
	var rej []candidateRejection
	for _, k := range order {
		prev, err := g.read.CandidatesIn(ctx, k.day, k.kind, k.cur)
		if err != nil || len(prev) == 0 {
			out = append(out, groups[k]...)
			continue
		}
		o, r := g.compare(k, prev, groups[k])
		out = append(out, o...)
		rej = append(rej, r...)
	}
	return out, rej
}

// compare applies the rule to one day and kind of one currency: prev is the effective run, now the new rows.
func (g *candidateGuard) compare(k runKey, prev, now []candidatecur.Row) ([]candidatecur.Row, []candidateRejection) {
	oldBy, newBy := byUnderlying(prev), byUnderlying(now)
	runID, at := now[0].RunID, now[0].ComputedAt
	var out []candidatecur.Row
	var rej []candidateRejection
	for _, ul := range underlyingOrder(now) {
		old := oldBy[ul]
		okBefore, okNow, reason, worse := g.judge(old, newBy[ul])
		if !worse {
			out = append(out, newBy[ul]...)
			continue
		}
		out = append(out, carried(old, runID, at)...)
		rej = append(rej, candidateRejection{Currency: k.cur, Symbol: old[0].Issuer, UnderlyingID: ul, Day: string(k.day),
			OkBefore: okBefore, OkNow: okNow, Reason: reason})
	}
	defer func() {
		if k.kind == "short_put" && k.cur == "USD" {
			g.markKept(runID, rej)
		}
	}()
	for _, ul := range underlyingOrder(prev) {
		if _, ok := newBy[ul]; ok {
			continue
		}
		old := oldBy[ul]
		okBefore, okNow, reason, worse := g.judge(old, nil)
		if !worse {
			continue
		}
		out = append(out, carried(old, runID, at)...)
		rej = append(rej, candidateRejection{Currency: k.cur, Symbol: old[0].Issuer, UnderlyingID: ul, Day: string(k.day),
			OkBefore: okBefore, OkNow: okNow, Reason: reason})
	}
	return out, rej
}

func byUnderlying(rows []candidatecur.Row) map[int][]candidatecur.Row {
	m := map[int][]candidatecur.Row{}
	for _, r := range rows {
		m[r.UnderlyingID] = append(m[r.UnderlyingID], r)
	}
	return m
}

func underlyingOrder(rows []candidatecur.Row) []int {
	var ids []int
	seen := map[int]bool{}
	for _, r := range rows {
		if !seen[r.UnderlyingID] {
			seen[r.UnderlyingID] = true
			ids = append(ids, r.UnderlyingID)
		}
	}
	return ids
}

// carried copies the previous rows into the new run: same values and times, the run id and computed_at of the new
// run, so the page that reads the newest run still sees them.
func carried(old []candidatecur.Row, runID string, at time.Time) []candidatecur.Row {
	out := make([]candidatecur.Row, len(old))
	for i, r := range old {
		r.RunID, r.ComputedAt = runID, at
		out[i] = r
	}
	return out
}

type contractKey struct {
	inst  int
	alias string
}

// judge tells whether the new rows of one underlying are clearly worse than the old ones because of the input.
func (g *candidateGuard) judge(old, now []candidatecur.Row) (okBefore, okNow int, reason string, worse bool) {
	if len(old) == 0 {
		return 0, countOk(now), "", false
	}
	if len(now) > 0 && versionsDiffer(old, now) {
		return 0, 0, "", false
	}
	nowBy := map[contractKey]candidatecur.Row{}
	for _, r := range now {
		nowBy[contractKey{r.InstrumentID, r.Alias}] = r
		if r.Status == "ok" {
			okNow++
		}
	}
	lost, faults := 0, 0
	counts := map[string]int{}
	for _, r := range old {
		if r.Status != "ok" {
			continue
		}
		okBefore++
		n, present := nowBy[contractKey{r.InstrumentID, r.Alias}]
		if present && n.Status == "ok" {
			continue
		}
		lost++
		why := "missing"
		if present {
			why = blockReason(n.Gates)
		}
		if why == "missing" || g.isInputFault(why) {
			faults++
			counts[why]++
		}
	}
	if okBefore < 1 || float64(okNow) >= g.th.MaxOkShare*float64(okBefore) || lost == 0 ||
		float64(faults) < g.th.MinFaultShare*float64(lost) {
		return okBefore, okNow, "", false
	}
	return okBefore, okNow, mainReason(counts), true
}

func countOk(rows []candidatecur.Row) int {
	n := 0
	for _, r := range rows {
		if r.Status == "ok" {
			n++
		}
	}
	return n
}

func versionsDiffer(old, now []candidatecur.Row) bool {
	if len(old) == 0 || len(now) == 0 {
		return false
	}
	a, b := old[0], now[0]
	if a.RuleVersion != b.RuleVersion {
		return true
	}
	switch {
	case a.SettingsVersion == nil && b.SettingsVersion == nil:
		return false
	case a.SettingsVersion == nil || b.SettingsVersion == nil:
		return true
	}
	return *a.SettingsVersion != *b.SettingsVersion
}

func (g *candidateGuard) isInputFault(reason string) bool {
	return slices.Contains(g.th.InputFaults, reason)
}

// blockReason is the reason of the first blocking gate of the stored gates text, "" when there is none.
func blockReason(gates string) string {
	var gs []struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal([]byte(gates), &gs) != nil {
		return ""
	}
	for _, g := range gs {
		if g.Status == string(compute.GateBlock) {
			return g.Reason
		}
	}
	return ""
}

// mainReason is the most frequent reason; a tie goes to the name that sorts first.
func mainReason(counts map[string]int) string {
	best, n := "", 0
	for why, c := range counts {
		if c > n || c == n && why < best {
			best, n = why, c
		}
	}
	return best
}
