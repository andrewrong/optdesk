package computefigures

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

//go:embed job.toml
var manifestBytes []byte

const (
	datasetReadings = "readings.reading"
	slotName        = "session_close"
	methodRatio     = "ratio"
	methodPercent   = "percentile"
	methodMAGap     = "ma_gap"
)

type marketSpec struct {
	ID     string   `toml:"id"`
	Method string   `toml:"method"`
	Series []string `toml:"series"`
}

// easeSpec is the [ease] table: the figure id and the seven series, the first of which names the subject.
type easeSpec struct {
	ID     string   `toml:"id"`
	Series []string `toml:"series"`
}

type manifest struct {
	ID      string `toml:"id"`
	IvIbkr  string `toml:"iv_ibkr"`
	IvpIbkr string `toml:"ivp_ibkr"`
	IvrIbkr string `toml:"ivr_ibkr"`
	// IvSubjects are the subjects whose IV rank and percentile are computed besides the underlyings with option rows:
	// the names iv_history collects as ETFs and indexes, by the calendar of the market they trade in.
	IvSubjects     map[string][]string `toml:"iv_subjects"`
	Hv30           string              `toml:"hv30"`
	Rv20           string              `toml:"rv20"`
	Rv20Indices    []string            `toml:"rv20_indices"`
	IvRv20         string              `toml:"iv_rv20"`
	IvRv20Series   map[string]string   `toml:"iv_rv20_series"`
	Rv60           string              `toml:"rv60"`
	Rv120          string              `toml:"rv120"`
	VolForecast    string              `toml:"vol_forecast"`
	VolEdge        string              `toml:"vol_edge"`
	VolForecastErr string              `toml:"vol_forecast_err"`
	Tech           string              `toml:"tech"`
	TechIndices    []string            `toml:"tech_indices"`
	Market         []marketSpec        `toml:"market"`
	Ease           easeSpec            `toml:"ease"`
	Family         []familySpec        `toml:"family"`
	Schedule       scheduleTable       `toml:"schedule"`
	// LegacyScanSessions is how many sessions before today the scan of missing_input readings looks back.
	LegacyScanSessions int `toml:"legacy_scan_sessions"`
	// Inputs is the [inputs] table: a figure id to the datasets whose keys of the same subject and day it reads.
	Inputs map[string][]string `toml:"inputs"`
}

type job struct {
	m      manifest
	sched  schedule
	stores ComputeStores
	figs   compute.Figures
	rules  compute.Rules
	units  compute.Units
	ops    compute.SeriesOps
	ease   compute.Ease // nil: the job stores no ease
	tech   *techStep    // nil: the job has no tech step (WithTech sets it)
	clk    clock.Clock
	rule   map[string]compute.Rule
	rv     *rvDirty
	legacy *legacyScan
	// discarded are the computed missing answers that yielded to a stored ok.
	discarded *discarded
	// recovered collects the keys for TakeRecovered.
	recovered *recoveredKeys
	// scope is set for the instance of one market (WithMarket); nil: the job of every market.
	scope *marketScope
	// barKey maps an underlying name to the key of obs.price_bar for it (WithBarKeys); nil declares no such input.
	barKey func(symbol string) string
}

type typedError struct {
	kind contracts.ErrorKind
	err  error
	// missing marks the error of a key whose input is missing (contracts.MissingInputError).
	missing bool
}

func (e *typedError) Error() string             { return e.err.Error() }
func (e *typedError) Unwrap() error             { return e.err }
func (e *typedError) Kind() contracts.ErrorKind { return e.kind }
func (e *typedError) MissingInput() bool        { return e.missing }

// needUpserter is a Retryable error when the readings store lacks UpsertReadings.
func needUpserter(s ComputeStores) *typedError {
	if _, ok := s.Readings.(readingkey.ReadingUpserter); !ok {
		return &typedError{kind: contracts.Retryable, err: errors.New("computefigures: the readings store has no UpsertReadings method")}
	}
	return nil
}

// upsertReadings writes rows by key through the store's ReadingUpserter.
func upsertReadings(ctx context.Context, s ComputeStores, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	u, ok := s.Readings.(readingkey.ReadingUpserter)
	if !ok {
		return readingkey.WriteCount{}, needUpserter(s)
	}
	return u.UpsertReadings(ctx, rows)
}

// New is a NewComputeFiguresFunc. It reads the embedded job.toml and finds every rule it names. The job
// it builds stores no ease.
func New(stores ComputeStores, figs compute.Figures, rules compute.Rules, units compute.Units,
	ops compute.SeriesOps, clk clock.Clock) (contracts.Job, error) {
	return NewWithEase(stores, figs, rules, units, ops, nil, clk)
}

// NewWithEase is a NewComputeFiguresEaseFunc. With a nil ease it is New; with one the job also plans and
// stores the key macro.ease|market|WALCL.
func NewWithEase(stores ComputeStores, figs compute.Figures, rules compute.Rules, units compute.Units,
	ops compute.SeriesOps, ease compute.Ease, clk clock.Clock) (contracts.Job, error) {
	if stores.Catalog == nil || stores.OptionEod == nil || stores.Terms == nil || stores.Names == nil ||
		stores.SessionDays == nil || stores.Series == nil || stores.Readings == nil {
		return nil, errors.New("computefigures: every store is required")
	}
	if figs == nil || rules == nil || units == nil || ops == nil || clk == nil {
		return nil, errors.New("computefigures: figures, rules, units, series ops and clock are required")
	}
	var m manifest
	if err := toml.Unmarshal(manifestBytes, &m); err != nil {
		return nil, fmt.Errorf("computefigures: manifest: %w", err)
	}
	if m.ID == "" || len(m.Market) == 0 {
		return nil, errors.New("computefigures: manifest needs an id and market figures")
	}
	if m.LegacyScanSessions <= 0 {
		return nil, errors.New("computefigures: manifest: legacy_scan_sessions must be positive")
	}
	sched, err := scheduleOf(m.Schedule)
	if err != nil {
		return nil, err
	}
	j := &job{m: m, sched: sched, stores: stores, figs: figs, rules: rules, units: units, ops: ops, ease: ease, clk: clk,
		rule: map[string]compute.Rule{}, rv: &rvDirty{}, legacy: &legacyScan{}, discarded: &discarded{},
		recovered: &recoveredKeys{}}
	if err := j.findRules(); err != nil {
		return nil, err
	}
	return j, nil
}

// findRules looks up every rule the manifest names and checks the series of each market figure.
func (j *job) findRules() error {
	ids := []string{j.m.IvrIbkr, j.m.IvpIbkr}
	for _, ms := range j.m.Market {
		if len(ms.Series) == 0 || (ms.Method == methodRatio && len(ms.Series) != 2) {
			return fmt.Errorf("computefigures: manifest: bad series of %s", ms.ID)
		}
		if ms.Method != methodRatio && ms.Method != methodPercent && ms.Method != methodMAGap {
			return fmt.Errorf("computefigures: manifest: unknown method of %s", ms.ID)
		}
		ids = append(ids, ms.ID)
	}
	if j.ease != nil {
		if err := checkEaseSpec(j.m.Ease); err != nil {
			return err
		}
		ids = append(ids, j.m.Ease.ID)
	}
	if j.hvOn() {
		if j.m.Hv30 == "" {
			return errors.New("computefigures: manifest: no hv30 id")
		}
		ids = append(ids, j.m.Hv30)
		volIDs, err := j.volRuleIDs()
		if err != nil {
			return err
		}
		ids = append(ids, volIDs...)
	}
	if j.m.Rv20 == "" || len(j.m.Rv20Indices) == 0 {
		return errors.New("computefigures: manifest: no rv20 id or rv20_indices")
	}
	ids = append(ids, j.m.Rv20)
	if j.m.IvRv20 == "" || len(j.m.IvRv20Series) == 0 {
		return errNoIvRv20
	}
	ids = append(ids, j.m.IvRv20)
	for _, id := range ids {
		r, ok := j.rules.Rule(id)
		if !ok {
			return fmt.Errorf("computefigures: no rule %q", id)
		}
		j.rule[id] = r
	}
	return nil
}

// ID is the stable name of the job.
func (j *job) ID() string { return j.m.ID }

func keyOf(name, kind, subj string) contracts.ExpectedKey {
	return contracts.ExpectedKey{DatasetID: datasetReadings, SubjectKey: name + "|" + kind + "|" + subj}
}

// parseKey splits "name|subject_kind|subject".
func parseKey(k string) (name, kind, subj string, ok bool) {
	p := strings.SplitN(k, "|", 3)
	if len(p) != 3 || p[0] == "" || p[1] == "" || p[2] == "" {
		return "", "", "", false
	}
	return p[0], p[1], p[2], true
}

// parseReadingKey is parseKey for a key of the readings dataset; any other dataset is not ok.
func parseReadingKey(k contracts.ExpectedKey) (name, kind, subj string, ok bool) {
	if k.DatasetID != datasetReadings {
		return "", "", "", false
	}
	return parseKey(k.SubjectKey)
}

func dayValue(d string) contracts.Day { return contracts.Day(d) }

// Plan lists one key per rule and subject, sorted, and the hash of the plan.
func (j *job) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	subs, dropped, err := listSubjects(ctx, j.stores, day)
	if err != nil {
		return nil, "", err
	}
	if dropped > 0 {
		slog.Info("computefigures: underlyings dropped for having only later rows", "day", string(day), "count", dropped)
	}
	var keys []contracts.ExpectedKey
	for _, name := range j.ivStatNames(subs) {
		for _, id := range []string{j.m.IvrIbkr, j.m.IvpIbkr} {
			keys = append(keys, keyOf(id, kindUnderlying, name))
		}
	}
	if j.hvOn() {
		for _, s := range subs {
			keys = append(keys, keyOf(j.m.Hv30, kindUnderlying, s.name))
			for _, id := range j.volIDs(s.name) {
				keys = append(keys, keyOf(id, kindUnderlying, s.name))
			}
		}
	}
	if j.takesMarketWide() {
		keys = append(keys, j.marketWideKeys()...)
	}
	sort.Slice(keys, func(a, b int) bool { return keys[a].SubjectKey < keys[b].SubjectKey })
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", j.m.ID, day)
	for _, k := range keys {
		name, _, _, _ := parseKey(k.SubjectKey)
		fmt.Fprintf(h, "%s|%s\n", k.SubjectKey, j.rule[name].Hash)
	}
	return keys, hex.EncodeToString(h.Sum(nil)), nil
}

// marketWideKeys are the keys of the figures that belong to no market: the RV20 and IV-RV20 of the US indices, the
// market series, the ease and the tech state.
func (j *job) marketWideKeys() []contracts.ExpectedKey {
	var keys []contracts.ExpectedKey
	for _, n := range j.m.Rv20Indices {
		keys = append(keys, keyOf(j.m.Rv20, kindUnderlying, n))
	}
	for _, n := range j.ivRv20Names() {
		keys = append(keys, keyOf(j.m.IvRv20, kindUnderlying, n))
	}
	for _, ms := range j.m.Market {
		keys = append(keys, keyOf(ms.ID, kindMarket, ms.Series[0]))
	}
	if j.ease != nil {
		keys = append(keys, keyOf(j.m.Ease.ID, kindMarket, j.m.Ease.Series[0]))
	}
	if j.tech != nil {
		keys = append(keys, keyOf(j.m.Tech, kindMarket, j.techSubject()))
	}
	return keys
}

// target is one planned key that Run resolved.
type target struct {
	rule compute.Rule
	subj subject
	spec marketSpec
	// awaitBar: a missing or older-than-the-day newest close means the bar has not arrived, so nothing is stored.
	awaitBar bool
	// needs are the inputs the figure requires, set once they are read.
	needs []need
}

// Run runs the steps in order: IV30, the HV30 and the vol step (only with PriceBars), the RV20 of the indices, the market
// figures, IVP and IVR on the stored IV30, then the ease.
// A key that fails does not stop the others.
func (j *job) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	if err := needUpserter(j.stores); err != nil {
		return contracts.JobResult{Err: err}
	}
	// The scan comes first, so the readings this run is about to store are not among the ones it selects.
	j.legacy.scan(ctx, j)
	return j.runKeys(ctx, day, keys, true)
}

// runKeys runs keys of day; openMissing makes a reading stored as missing_input a retryable failure of the run.
func (j *job) runKeys(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey, openMissing bool) contracts.JobResult {
	r := &runState{j: j, ctx: ctx, kept: context.WithoutCancel(ctx), day: day, openMissing: openMissing}
	var market []target
	var l underlyingLists
	var rvs, ivrvs []string
	var ease, tech *target
	var under map[string]subject
	for _, k := range keys {
		name, kind, subj, ok := parseReadingKey(k)
		if !ok {
			r.fail(contracts.Permanent, fmt.Errorf("computefigures: bad key %q", k.SubjectKey))
			continue
		}
		rule, known := j.rule[name]
		switch {
		case j.isTechKey(name, kind, subj):
			tech = &target{rule: j.rule[name], subj: subject{kind: kind, name: subj}}
		case known && kind == kindMarket && j.isEaseKey(name, subj):
			ease = &target{rule: rule, subj: subject{kind: kind, name: subj}}
		case known && kind == kindMarket:
			spec, found := j.marketSpec(name, subj)
			if !found {
				r.fail(contracts.Permanent, fmt.Errorf("computefigures: unknown key %q", k.SubjectKey))
				continue
			}
			market = append(market, target{rule: rule, subj: subject{kind: kind, name: subj}, spec: spec})
		case known && j.isRv20Key(name, kind, subj):
			rvs = append(rvs, subj)
		case known && j.isIvRv20Key(name, kind, subj):
			ivrvs = append(ivrvs, subj)
		case j.isIvStatKey(name, kind):
			l.ivs = append(l.ivs, j.ivStatTarget(name, subj))
		case known && kind == kindUnderlying:
			under = r.addUnderlying(&l, under, rule, subj)
		default:
			r.fail(contracts.Permanent, fmt.Errorf("computefigures: unknown key %q", k.SubjectKey))
		}
	}
	r.returned = len(keys)
	r.runHv30(l.hvs)
	r.runVol(l.vols)
	r.runRv20(rvs)
	r.runMarket(market)
	if tech != nil {
		r.runTech(*tech)
	}
	r.runIvRv20(ivrvs)
	r.runIvStats(l.ivs)
	if ease != nil {
		r.runEase(*ease)
	}
	return r.result()
}

// result is the JobResult of the run so far.
func (r *runState) result() contracts.JobResult {
	res := contracts.JobResult{Returned: r.returned, Usable: r.usable}
	switch {
	case r.firstErr != nil:
		res.Err = r.firstErr
	case r.missingErr != nil:
		res.Err = r.missingErr
	case r.settledErr != nil:
		res.Err = r.settledErr
	}
	return res
}

// underlyingLists are the underlying targets of a Run by step.
type underlyingLists struct{ hvs, vols, ivs []target }

// add puts t in the list of its step: HV30 (only with PriceBars), the vol step, else IVP and IVR.
func (l *underlyingLists) add(j *job, t target) {
	switch name := t.rule.ID; {
	case j.hvOn() && name == j.m.Hv30:
		l.hvs = append(l.hvs, t)
	case j.hvOn() && j.isVolID(name):
		l.vols = append(l.vols, t)
	default:
		l.ivs = append(l.ivs, t)
	}
}

// addUnderlying puts the key of an underlying with option rows in the list of its step; the map of subjects is read
// once and returned. A name without option rows is a retryable failure.
func (r *runState) addUnderlying(l *underlyingLists, under map[string]subject, rule compute.Rule, name string) map[string]subject {
	if under == nil {
		under = r.underlyings()
	}
	s, found := under[name]
	if !found {
		r.fail(contracts.Retryable, fmt.Errorf("computefigures: %s has no option rows on %s", name, r.day))
		return under
	}
	l.add(r.j, target{rule: rule, subj: s})
	return under
}

// underlyings lists the subjects of the as-of day by name; a failed listing is a retryable failure and an empty map.
func (r *runState) underlyings() map[string]subject {
	subs, dropped, err := listSubjects(r.ctx, r.j.stores, r.day)
	if dropped > 0 {
		slog.Info("computefigures: underlyings dropped for having only later rows", "day", string(r.day), "count", dropped)
	}
	under := map[string]subject{}
	if err != nil {
		r.fail(contracts.Retryable, err)
		return under
	}
	for _, s := range subs {
		under[s.name] = s
	}
	return under
}

func (j *job) marketSpec(id, series string) (marketSpec, bool) {
	for _, ms := range j.m.Market {
		if ms.ID == id && ms.Series[0] == series {
			return ms, true
		}
	}
	return marketSpec{}, false
}

func dateOf(d contracts.Day) types.SerializableDate {
	t, _ := parseDay(d)
	return types.SerializableDate{Time: t}
}
